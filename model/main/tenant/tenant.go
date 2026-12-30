package tenant

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	"filippo.io/age"
	securejoin "github.com/cyphar/filepath-securejoin"
	migratex "github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant/migrate"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/encryptor"
	accountm "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/common/timezone"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/util/e"
)

type Tenant struct {
	Data *entmain.Tenant
}

func NewTenant(data *entmain.Tenant) *Tenant {
	return &Tenant{
		Data: data,
	}
}

// TODO should be other way around account.IsOwner()?
func (qq *Tenant) IsOwner(account *accountm.Account) bool {
	return qq.Data.QueryAccountAssignment().Where(
		tenantaccountassignment.AccountID(account.Data.ID),
		tenantaccountassignment.RoleEQ(tenantrole.Owner),
	).ExistX(context.Background()) // TODO pass in ctx?
}

// SignOutMembers ends all sessions of the members except the one of the acting owner. It keeps SSO
// sessions, because the identity provider decides on the second factor there.
func (qq *Tenant) SignOutMembers(ctx ctxx.Context, currentSessionHash string) error {
	_, err := ctx.MainCtx().MainTx.Session.Delete().
		Where(
			session.HasAccountWith(account.HasTenantAssignmentWith(
				tenantaccountassignment.TenantID(qq.Data.ID),
				tenantaccountassignment.Or(
					tenantaccountassignment.ExpiresAtIsNil(),
					tenantaccountassignment.ExpiresAtGT(time.Now()),
				),
			)),
			session.Or(session.IsSSOSessionIsNil(), session.IsSSOSession(false)),
			session.ValueNEQ(currentSessionHash),
		).
		Exec(ctx)
	if err != nil {
		log.Println(err)
	}
	return err
}

func (qq *Tenant) IsInitialized() bool {
	return qq.Data.InitializedAt != nil && !qq.Data.InitializedAt.IsZero()
}

// caller has to close tenantDB, usually done in defer function in main.go
func (qq *Tenant) Init(
	devMode bool,
	metaPath string,
	migrationsTenantFS fs.FS,
) (*sqlx.TenantDB, error) {
	if encryptor.NilableX25519MainIdentity == nil {
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "App not unlocked yet. Please try again later.")
	}

	tenantIdentity, err := age.GenerateX25519Identity()
	if err != nil {
		log.Println(err)
		return nil, err
	}

	// added to clients list on demand
	tenantDB, err := qq.initDB(devMode, metaPath, migrationsTenantFS, tenantIdentity)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return tenantDB, nil
}

// caller has to close db
func (qq *Tenant) OpenDB(devMode bool, metaPath string) (*sqlx.TenantDB, error) {
	if !qq.IsInitialized() {
		// TODO StatusAccepted or StatusServiceUnavailable? the latter may not process nackbar...
		return nil, e.NewHTTPErrorf(http.StatusAccepted, "Organization not initialized yet. Please try again later.")
	}

	client, err := qq.openDB(devMode, metaPath, false)
	if err != nil {
		log.Println(err)
		return nil, e.NewHTTPErrorf(http.StatusInternalServerError, "Error opening organization database. Please try again later.")
	}

	return client, err
}

func (qq *Tenant) tenantDataSourceURL(metaPath string, shouldCreateDirs bool) (string, string, error) {
	tenantDBPath, err := qq.dbPath(metaPath, shouldCreateDirs)
	if err != nil {
		log.Println(err)
		return "", "", err
	}

	return fmt.Sprintf("file:%s?%s", tenantDBPath, sqlx.SQLiteQueryParamsReadOnly),
		fmt.Sprintf("file:%s?%s", tenantDBPath, sqlx.SQLiteQueryParamsReadWrite),
		nil
}

// caller has to close connection
func (qq *Tenant) openDB(devMode bool, metaPath string, shouldCreateDirs bool) (*sqlx.TenantDB, error) {
	readOnlyTenantDataSourceURL, readWriteTenantDataSourceURL, err := qq.tenantDataSourceURL(metaPath, shouldCreateDirs)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	tenantClient := sqlx.NewTenantDB(readOnlyTenantDataSourceURL, readWriteTenantDataSourceURL)

	if devMode {
		tenantClient.Debug()
	}

	return tenantClient, nil
}

func (qq *Tenant) dbPath(metaPath string, shouldCreateDirs bool) (string, error) {
	tenantDBPath, err := pathx.TenantDBPath(metaPath, qq.Data.PublicID.String())
	if err != nil {
		log.Println(err)
		return "", err
	}
	if shouldCreateDirs {
		err = os.MkdirAll(tenantDBPath, 0777)
		if err != nil {
			log.Println(err)
			return "", err
		}
	}
	tenantDBPath, err = securejoin.SecureJoin(tenantDBPath, "tenant.sqlite3")
	if err != nil {
		log.Println(err)
		return "", err
	}
	return tenantDBPath, nil
}

func (qq *Tenant) ExecuteDBMigrations(
	devMode bool,
	metaPath string,
	migrationsTenantFS fs.FS,
	tenantDB *sqlx.TenantDB, // TODO?
) error {
	ctx := context.Background()

	if devMode {
		log.Println("Running in development mode")
		if err := dropTenantViews(ctx, tenantDB); err != nil {
			log.Println(err)
			return err
		}

		// TODO
		// fails for tables that reference themselves (O2M with same type), for example files
		// (parent_id) because in the migration, a copy of the table files is created, but
		// parent_id still references the `files` table instead of the copied table;
		// ent disables foreign keys, but it seems it has no effect
		//
		// hint from docs that might help fixing:
		// It is not possible to enable or disable foreign key constraints in the middle of a
		// multi-statement transaction (when SQLite is not in autocommit mode).
		// Attempting to do so does not return an error; it simply has no effect.
		// https://www.sqlite.org/foreignkeys.html
		//
		// if auto migration fails because of foreign key constraint violation,
		// just create migration scripts and execute them manually
		if err := addMetadataPublicIDColumns(ctx, tenantDB); err != nil {
			log.Printf("failed creating schema columns: %v", err)
			return err
		}
		if err := tenantDB.ReadWriteConn.Schema.Create(
			ctx,
			migrate.WithDropIndex(true),
			migrate.WithDropColumn(true),
			entx.WithFileSourceDefault(),
			entx.WithInboxTransferDefault(),
		); err != nil {
			log.Printf("failed creating schema resources: %v", err)
			return err
		}
	} else {
		err := qq.migrateTenant(migrationsTenantFS, metaPath, tenantDB)
		if err != nil {
			log.Println(err)
			return err
		}
	}
	if err := ensureTenantViews(ctx, tenantDB); err != nil {
		log.Println(err)
		return err
	}

	return nil
}

func addMetadataPublicIDColumns(ctx context.Context, tenantDB *sqlx.TenantDB) error {
	for _, table := range []string{"document_types", "properties", "tags"} {
		tableQuery := fmt.Sprintf(
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = '%s'",
			table,
		)
		tableCount, err := sqliteCount(ctx, tenantDB, tableQuery)
		if err != nil {
			log.Printf("failed inspecting %s table: %v", table, err)
			return err
		}
		if tableCount == 0 {
			continue
		}
		query := fmt.Sprintf(
			"SELECT COUNT(*) FROM pragma_table_info('%s') WHERE name = 'public_id'",
			table,
		)
		count, err := sqliteCount(ctx, tenantDB, query)
		if err != nil {
			log.Printf("failed inspecting %s.public_id: %v", table, err)
			return err
		}
		if count != 0 {
			continue
		}
		query = fmt.Sprintf("ALTER TABLE `%s` ADD COLUMN `public_id` text NULL", table)
		if _, err := tenantDB.ReadWriteConn.ExecContext(ctx, query); err != nil {
			log.Printf("failed adding %s.public_id: %v", table, err)
			return err
		}
	}
	return nil
}

func sqliteCount(ctx context.Context, tenantDB *sqlx.TenantDB, query string) (int, error) {
	rows, err := tenantDB.ReadWriteConn.QueryContext(ctx, query)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Println(err)
		}
	}()
	if !rows.Next() {
		return 0, fmt.Errorf("SQLite count query returned no result")
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

func (qq *Tenant) migrateTenant(
	migrationsTenantFS fs.FS,
	metaPath string,
	tenantDB *sqlx.TenantDB,
) (returnErr error) {
	drv, err := iofs.New(migrationsTenantFS, ".")
	if err != nil {
		log.Printf("failed reading migration filesystem: %v", err)
		return err
	}

	// TODO shouldCreateDirs okay? should already exists...
	_, readWriteTenantDataSourceURL, err := qq.tenantDataSourceURL(metaPath, false)
	if err != nil {
		log.Println(err)
		return errors.Join(err, drv.Close())
	}
	// necessary because `PRAGMA foreign_keys = off` doesn't work in many
	// circumstances
	readWriteTenantDataSourceURL = strings.Replace(
		readWriteTenantDataSourceURL,
		"_foreign_keys=1",
		"_foreign_keys=0",
		1,
	)

	// sqlite is pure go driver; sqlite3 is with cgo
	// TODO can it lead to conflicts if db is opened a second time?
	// TODO disable foreign keys?
	migx, err := migratex.NewWithSourceInstance(
		"migrationsTenantFS",
		drv,
		dialect.SQLite+"://"+readWriteTenantDataSourceURL,
	)
	if err != nil {
		log.Printf("failed loading migration instance: %v", err)
		return errors.Join(err, drv.Close())
	}
	defer func() {
		srcErr, dbErr := migx.Close()
		if srcErr != nil || dbErr != nil {
			log.Println(srcErr, dbErr)
			returnErr = errors.Join(returnErr, srcErr, dbErr)
		}
	}()
	version, dirty, err := migx.Version()
	if err != nil && !errors.Is(err, migratex.ErrNilVersion) {
		return err
	}
	if dirty {
		return migratex.ErrDirty{Version: int(version)}
	}
	hasPending := errors.Is(err, migratex.ErrNilVersion)
	if !hasPending {
		_, err = drv.Next(version)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		hasPending = err == nil
	}
	if hasPending {
		if err := dropTenantViews(context.Background(), tenantDB); err != nil {
			return err
		}
	}
	err = migx.Up()
	if err != nil && !errors.Is(err, migratex.ErrNoChange) {
		log.Printf("failed running migrations up: %v", err)
		return err
	}

	return nil
}

// caller has to close tenantDB, usually done in main.go defer if added to tenantDBs map
func (qq *Tenant) initDB(
	devMode bool,
	metaPath string,
	migrationsTenantFS fs.FS,
	tenantIdentity *age.X25519Identity,
) (*sqlx.TenantDB, error) {
	ctx := context.Background()

	// TODO not very efficient also opened in ExecuteDBMigrations
	tenantClient, err := qq.openDB(devMode, metaPath, true)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	// defer tenantClient.Close() // closed in main.go defer

	err = qq.ExecuteDBMigrations(devMode, metaPath, migrationsTenantFS, tenantClient)
	if err != nil {
		log.Println(err)
		return nil, errors.Join(err, tenantClient.Close())
	}

	// create users in tenant db before the tenant is marked as initialized, because users of an
	// initialized tenant are allowed to access it; users created by an interrupted earlier
	// attempt are kept
	if err := qq.createUsers(ctx, tenantClient); err != nil {
		log.Println(err)
		return nil, errors.Join(err, tenantClient.Close())
	}

	_, err = qq.Data.Update().
		SetInitializedAt(time.Now()).
		SetX25519IdentityEncrypted(entx.NewEncryptedX25519Identity(tenantIdentity)).
		ClearMaintenanceModeEnabledAt().
		Save(ctx)
	if err != nil {
		log.Println(err)
		return nil, errors.Join(err, tenantClient.Close())
	}

	return tenantClient, nil
}

// createUsers creates the tenant DB users of the tenant's accounts that have none yet.
func (qq *Tenant) createUsers(ctx context.Context, tenantClient *sqlx.TenantDB) error {
	// only the assignment to this tenant; the account may belong to other tenants too
	accounts, err := qq.Data.QueryAccounts().
		WithTenantAssignment(func(query *entmain.TenantAccountAssignmentQuery) {
			query.Where(tenantaccountassignment.TenantID(qq.Data.ID))
		}).
		All(ctx)
	if err != nil {
		return err
	}
	for _, accountx := range accounts {
		if len(accountx.Edges.TenantAssignment) != 1 {
			// should never happen, an account is assigned to a tenant once
			log.Printf(
				"account %d has %d assignments to tenant %d",
				accountx.ID,
				len(accountx.Edges.TenantAssignment),
				qq.Data.ID,
			)
			continue
		}
		userExists, err := tenantClient.ReadWriteConn.User.Query().
			Where(user.AccountID(accountx.ID)).
			Exist(ctx)
		if err != nil {
			return err
		}
		if userExists {
			continue
		}

		_, err = tenantClient.ReadWriteConn.User.Create().
			SetAccountID(accountx.ID).
			SetRole(accountx.Edges.TenantAssignment[0].Role).
			SetEmail(accountx.Email).
			SetFirstName(accountx.FirstName).
			SetLastName(accountx.LastName).
			Save(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}

func (qq *Tenant) Name() string {
	return qq.Data.Name
}

func (qq *Tenant) Rename(ctx ctxx.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please enter a name.")
	}
	tenantx, err := ctx.MainCtx().MainTx.Tenant.UpdateOneID(qq.Data.ID).SetName(name).Save(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	qq.Data = tenantx
	return nil
}

// SetCountry leaves explicit time zone overrides intact.
func (qq *Tenant) SetCountry(ctx ctxx.Context, value country.Country) error {
	tenantx, err := ctx.MainCtx().MainTx.Tenant.UpdateOneID(qq.Data.ID).SetCountry(value).Save(ctx)
	if err != nil {
		return err
	}
	qq.Data = tenantx
	return nil
}

// SetTimeZone changes how members see timestamps without changing stored instants.
func (qq *Tenant) SetTimeZone(ctx ctxx.Context, name string) error {
	update := ctx.MainCtx().MainTx.Tenant.UpdateOneID(qq.Data.ID)
	switch {
	case name == "":
		update.ClearTimeZone()
	case timezone.IsValid(name):
		update.SetTimeZone(name)
	default:
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid time zone.")
	}
	tenantx, err := update.Save(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	qq.Data = tenantx
	return nil
}

// SetPermanentDeletionAllowed sets whether users may permanently delete files in the Trash.
func (qq *Tenant) SetPermanentDeletionAllowed(ctx ctxx.Context, isAllowed bool) error {
	update := ctx.MainCtx().MainTx.Tenant.UpdateOneID(qq.Data.ID)
	if isAllowed {
		update.ClearPermanentDeletionDisabledAt()
	} else {
		update.SetPermanentDeletionDisabledAt(time.Now())
	}
	tenantx, err := update.Save(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	qq.Data = tenantx
	return nil
}

func (qq *Tenant) AddAccountAssignment(
	ctx ctxx.Context,
	accountm *accountm.Account,
	role tenantrole.TenantRole,
	isOwningTenant bool,
	isDefault bool,
) error {
	_, err := ctx.VisitorCtx().MainTx.TenantAccountAssignment.Create().
		SetTenantID(qq.Data.ID).
		SetAccountID(accountm.Data.ID).
		SetRole(role).
		SetIsOwningTenant(isOwningTenant).
		SetIsDefault(isDefault).
		Save(ctx)
	if err != nil {
		return err
	}

	return nil
}

func (qq *Tenant) SetMaxUploadSizeMibOverride(ctx ctxx.Context, maxUploadSizeMib int64) error {
	tenantx, err := qq.Data.Update().
		SetMaxUploadSizeMibOverride(maxUploadSizeMib).
		Save(ctx)
	if err != nil {
		return err
	}

	qq.Data = tenantx

	return nil
}

func (qq *Tenant) ClearMaxUploadSizeMibOverride(ctx ctxx.Context) error {
	tenantx, err := qq.Data.Update().
		ClearMaxUploadSizeMibOverride().
		Save(ctx)
	if err != nil {
		return err
	}

	qq.Data = tenantx

	return nil
}
