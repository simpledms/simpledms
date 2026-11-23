package server

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/simpledms/simpledms/db/entmain"
	migratemain "github.com/simpledms/simpledms/db/entmain/migrate"
	"github.com/simpledms/simpledms/db/entmain/systemconfig"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/encryptor"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/util/ocrutil"
)

// These tests pin how startup copies SIMPLEDMS_* variables into the stored system config:
// first boot copies them, SIMPLEDMS_OVERRIDE_DB_CONFIG=true copies the set ones again on
// restart (TLS before the main identity is available, the rest after), and without the flag
// a restart ignores them.
//
// Each scenario runs in a fresh process, as a real server start does: startup reads
// process-wide state (the cached OCR limit in ocrutil, the main identity in encryptor) and
// stops the process with log.Fatalln on invalid input.

const (
	startupProcessTestEnv     = "CONFIG_ENV_TEST_STARTUP_PROCESS"
	startupProcessMetaPathEnv = "CONFIG_ENV_TEST_META_PATH"
)

var passLinePattern = regexp.MustCompile(`(?m)^PASS$`)

// storedSystemConfig is the stored system config row without timestamps, audit columns and
// the generated identity itself.
type storedSystemConfig struct {
	RowCount                          int
	IsInitialized                     bool
	IsIdentityTheMainIdentity         bool
	IsIdentityEncryptedWithPassphrase bool

	S3Endpoint        string
	S3AccessKeyID     string
	S3SecretAccessKey string
	S3BucketName      string
	S3UseSsl          bool

	TLSEnableAutocert     bool
	TLSCertFilepath       string
	TLSPrivateKeyFilepath string
	TLSAutocertEmail      string
	TLSAutocertHosts      []string

	MailerHost               string
	MailerPort               int
	MailerUsername           string
	MailerPassword           string
	IsMailerPasswordNull     bool
	MailerFrom               string
	MailerInsecureSkipVerify bool
	MailerUseImplicitSslTLS  bool

	TurnstileSiteKey       string
	IsTurnstileSiteKeyNull bool
	TurnstileSecret        string
	IsTurnstileSecretNull  bool

	OcrTikaURL        string
	OcrXbergURL       string
	IsOcrXbergURLNull bool
	GotenbergURL      string
	OcrMaxFileSizeMib int64
	MaxUploadSizeMib  int64
}

func defaultStoredSystemConfig() storedSystemConfig {
	return storedSystemConfig{
		RowCount:                  1,
		IsInitialized:             true,
		IsIdentityTheMainIdentity: true,
		// the schema default is true, but first boot stores the unset variable as false
		S3UseSsl: false,
		// an unset or blank host list is stored as an empty list
		TLSAutocertHosts:  []string{},
		MailerPort:        25,
		OcrMaxFileSizeMib: ocrutil.DefaultMaxFileSizeMiB,
	}
}

var firstBootConfigEnv = map[string]string{
	"SIMPLEDMS_S3_ENDPOINT":                 "s3-a.example:9000",
	"SIMPLEDMS_S3_ACCESS_KEY_ID":            "access-a",
	"SIMPLEDMS_S3_SECRET_ACCESS_KEY":        "s3-secret-a",
	"SIMPLEDMS_S3_BUCKET_NAME":              "bucket-a",
	"SIMPLEDMS_S3_USE_SSL":                  "true",
	"SIMPLEDMS_TLS_ENABLE_AUTOCERT":         "true",
	"SIMPLEDMS_TLS_CERT_FILEPATH":           "/etc/a/cert.pem",
	"SIMPLEDMS_TLS_PRIVATE_KEY_FILEPATH":    "/etc/a/key.pem",
	"SIMPLEDMS_TLS_AUTOCERT_EMAIL":          "tls-a@example.com",
	"SIMPLEDMS_TLS_AUTOCERT_HOSTS":          "a.example, www.a.example",
	"SIMPLEDMS_MAILER_HOST":                 " smtp-a.example ",
	"SIMPLEDMS_MAILER_PORT":                 "587",
	"SIMPLEDMS_MAILER_USERNAME":             "mailer-a",
	"SIMPLEDMS_MAILER_PASSWORD":             "mailer-secret-a",
	"SIMPLEDMS_MAILER_FROM":                 "from-a@example.com",
	"SIMPLEDMS_MAILER_INSECURE_SKIP_VERIFY": "true",
	"SIMPLEDMS_MAILER_USE_IMPLICIT_SSL_TLS": "true",
	"SIMPLEDMS_TURNSTILE_SITE_KEY":          "  site-a  ",
	"SIMPLEDMS_TURNSTILE_SECRET":            " turnstile-secret-a\n",
	"SIMPLEDMS_OCR_TIKA_URL":                "http://tika-a:9998",
	"SIMPLEDMS_OCR_XBERG_URL":               "http://xberg-a:8000",
	"SIMPLEDMS_GOTENBERG_URL":               "http://gotenberg-a:3000",
	"SIMPLEDMS_OCR_MAX_FILE_SIZE_MIB":       "40",
	"SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB":    "100",
}

func firstBootStoredSystemConfig() storedSystemConfig {
	return storedSystemConfig{
		RowCount:                  1,
		IsInitialized:             true,
		IsIdentityTheMainIdentity: true,
		S3Endpoint:                "s3-a.example:9000",
		S3AccessKeyID:             "access-a",
		S3SecretAccessKey:         "s3-secret-a",
		S3BucketName:              "bucket-a",
		S3UseSsl:                  true,
		TLSEnableAutocert:         true,
		TLSCertFilepath:           "/etc/a/cert.pem",
		TLSPrivateKeyFilepath:     "/etc/a/key.pem",
		TLSAutocertEmail:          "tls-a@example.com",
		// hosts are split at commas without trimming
		TLSAutocertHosts: []string{"a.example", " www.a.example"},
		// only Turnstile values are trimmed
		MailerHost:               " smtp-a.example ",
		MailerPort:               587,
		MailerUsername:           "mailer-a",
		MailerPassword:           "mailer-secret-a",
		MailerFrom:               "from-a@example.com",
		MailerInsecureSkipVerify: true,
		MailerUseImplicitSslTLS:  true,
		TurnstileSiteKey:         "site-a",
		TurnstileSecret:          "turnstile-secret-a",
		OcrTikaURL:               "http://tika-a:9998",
		OcrXbergURL:              "http://xberg-a:8000",
		GotenbergURL:             "http://gotenberg-a:3000",
		OcrMaxFileSizeMib:        40,
		MaxUploadSizeMib:         100,
	}
}

var overrideConfigEnv = map[string]string{
	"SIMPLEDMS_S3_ENDPOINT":          "s3-b.example:9000",
	"SIMPLEDMS_S3_ACCESS_KEY_ID":     "access-b",
	"SIMPLEDMS_S3_SECRET_ACCESS_KEY": "s3-secret-b",
	"SIMPLEDMS_S3_BUCKET_NAME":       "bucket-b",
	// only the exact value "true" is true
	"SIMPLEDMS_S3_USE_SSL":                  "1",
	"SIMPLEDMS_TLS_ENABLE_AUTOCERT":         "TRUE",
	"SIMPLEDMS_TLS_CERT_FILEPATH":           "/etc/b/cert.pem",
	"SIMPLEDMS_TLS_PRIVATE_KEY_FILEPATH":    "/etc/b/key.pem",
	"SIMPLEDMS_TLS_AUTOCERT_EMAIL":          "tls-b@example.com",
	"SIMPLEDMS_TLS_AUTOCERT_HOSTS":          "b.example,www.b.example ",
	"SIMPLEDMS_MAILER_HOST":                 " smtp-b.example ",
	"SIMPLEDMS_MAILER_PORT":                 "2525",
	"SIMPLEDMS_MAILER_USERNAME":             "mailer-b",
	"SIMPLEDMS_MAILER_PASSWORD":             "mailer-secret-b",
	"SIMPLEDMS_MAILER_FROM":                 "from-b@example.com",
	"SIMPLEDMS_MAILER_INSECURE_SKIP_VERIFY": "yes",
	"SIMPLEDMS_MAILER_USE_IMPLICIT_SSL_TLS": "false",
	"SIMPLEDMS_TURNSTILE_SITE_KEY":          "\tsite-b ",
	"SIMPLEDMS_TURNSTILE_SECRET":            " turnstile-secret-b ",
	"SIMPLEDMS_OCR_TIKA_URL":                "http://tika-b:9998",
	"SIMPLEDMS_OCR_XBERG_URL":               "http://xberg-b:8000",
	"SIMPLEDMS_GOTENBERG_URL":               "http://gotenberg-b:3000",
	"SIMPLEDMS_OCR_MAX_FILE_SIZE_MIB":       "60",
	"SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB":    "200",
}

func overrideStoredSystemConfig() storedSystemConfig {
	return storedSystemConfig{
		RowCount:                  1,
		IsInitialized:             true,
		IsIdentityTheMainIdentity: true,
		S3Endpoint:                "s3-b.example:9000",
		S3AccessKeyID:             "access-b",
		S3SecretAccessKey:         "s3-secret-b",
		S3BucketName:              "bucket-b",
		S3UseSsl:                  false,
		TLSEnableAutocert:         false,
		TLSCertFilepath:           "/etc/b/cert.pem",
		TLSPrivateKeyFilepath:     "/etc/b/key.pem",
		TLSAutocertEmail:          "tls-b@example.com",
		TLSAutocertHosts:          []string{"b.example", "www.b.example "},
		MailerHost:                " smtp-b.example ",
		MailerPort:                2525,
		MailerUsername:            "mailer-b",
		MailerPassword:            "mailer-secret-b",
		MailerFrom:                "from-b@example.com",
		MailerInsecureSkipVerify:  false,
		MailerUseImplicitSslTLS:   false,
		TurnstileSiteKey:          "site-b",
		TurnstileSecret:           "turnstile-secret-b",
		OcrTikaURL:                "http://tika-b:9998",
		OcrXbergURL:               "http://xberg-b:8000",
		GotenbergURL:              "http://gotenberg-b:3000",
		OcrMaxFileSizeMib:         60,
		MaxUploadSizeMib:          200,
	}
}

func TestConfigEnvFirstBootWithoutVariablesStoresDefaults(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	_, runtimeConfig := startConfigEnvTestServer(t, mainDB, false)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, defaultStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, ocrutil.DefaultMaxFileSizeMiB)
	assertRuntimeSystemConfig(t, runtimeConfig, false, "", "", "SimpleDMS")
}

func TestConfigEnvFirstBootWithBlankVariablesStoresDefaults(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	for name := range firstBootConfigEnv {
		t.Setenv(name, "")
	}
	t.Setenv("SIMPLEDMS_ALLOW_INSECURE_COOKIES", "")
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_ID", "")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_NAME", "")

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	_, runtimeConfig := startConfigEnvTestServer(t, mainDB, false)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, defaultStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, ocrutil.DefaultMaxFileSizeMiB)
	assertRuntimeSystemConfig(t, runtimeConfig, false, "", "", "SimpleDMS")
}

func TestConfigEnvFirstBootCopiesVariables(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	setConfigEnv(t, firstBootConfigEnv)
	t.Setenv("SIMPLEDMS_ALLOW_INSECURE_COOKIES", "1")
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", " https://dms.example.com ")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_ID", " example.com ")
	t.Setenv("SIMPLEDMS_WEBAUTHN_RP_NAME", " Example DMS ")

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	_, runtimeConfig := startConfigEnvTestServer(t, mainDB, false)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, firstBootStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, 40)
	assertRuntimeSystemConfig(
		t,
		runtimeConfig,
		true,
		"https://dms.example.com",
		"example.com",
		"Example DMS",
	)
}

func TestConfigEnvFirstBootInvalidOCRMaxFileSizeStoresDefault(t *testing.T) {
	for _, value := range []string{"abc", "0", "-5"} {
		t.Run(value, func(t *testing.T) {
			metaPath, isStartupProcess := runStartupProcess(t, "")
			if !isStartupProcess {
				return
			}

			t.Setenv(ocrutil.MaxFileSizeMiBEnvVar, value)

			mainDB := openConfigEnvTestMainDB(t, metaPath)
			startConfigEnvTestServer(t, mainDB, false)

			assertStoredSystemConfig(
				t,
				readStoredSystemConfig(t, mainDB, metaPath),
				defaultStoredSystemConfig(),
			)
		})
	}
}

// First boot reads the OCR limit through the process-wide ocrutil cache, not from the variable.
func TestConfigEnvFirstBootStoresCachedOCRMaxFileSize(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	ocrutil.SetMaxFileSizeMiB(30)
	t.Setenv(ocrutil.MaxFileSizeMiBEnvVar, "40")

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	startConfigEnvTestServer(t, mainDB, false)

	want := defaultStoredSystemConfig()
	want.OcrMaxFileSizeMib = 30
	assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), want)
}

// With the override flag, the override after the identity also runs on first boot, so the
// variables it reads are copied again.
func TestConfigEnvFirstBootWithOverrideAlsoAppliesOverride(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	setConfigEnv(t, firstBootConfigEnv)

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	startConfigEnvTestServer(t, mainDB, true)

	assertStoredSystemConfig(
		t,
		readStoredSystemConfig(t, mainDB, metaPath),
		firstBootStoredSystemConfig(),
	)
}

// The override after the identity also runs on first boot, so a blank mailer port must not
// stop the first boot either.
func TestConfigEnvFirstBootWithOverrideBlankMailerPortStoresDefault(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	t.Setenv("SIMPLEDMS_MAILER_PORT", "")

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	startConfigEnvTestServer(t, mainDB, true)

	assertStoredSystemConfig(
		t,
		readStoredSystemConfig(t, mainDB, metaPath),
		defaultStoredSystemConfig(),
	)
}

// The override after the identity also runs on first boot, so a blank upload limit must not
// stop the first boot either.
func TestConfigEnvFirstBootWithOverrideBlankUploadMaxFileSizeStoresDefault(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	t.Setenv("SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB", "")

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	startConfigEnvTestServer(t, mainDB, true)

	assertStoredSystemConfig(
		t,
		readStoredSystemConfig(t, mainDB, metaPath),
		defaultStoredSystemConfig(),
	)
}

func TestConfigEnvRestartWithoutOverrideIgnoresVariables(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, firstBootConfigEnv)
	startConfigEnvTestServer(t, mainDB, false)

	setConfigEnv(t, overrideConfigEnv)
	restartConfigEnvTestServer(t, mainDB, false)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, firstBootStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, 40)
}

func TestConfigEnvRestartWithOverrideAppliesSetVariables(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, firstBootConfigEnv)
	startConfigEnvTestServer(t, mainDB, false)

	setConfigEnv(t, overrideConfigEnv)
	restartConfigEnvTestServer(t, mainDB, true)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, overrideStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, 60)
}

func TestConfigEnvRestartWithOverrideKeepsUnsetVariables(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, overrideConfigEnv)
	startConfigEnvTestServer(t, mainDB, true)

	for name := range overrideConfigEnv {
		unsetConfigEnv(t, name)
	}
	restartConfigEnvTestServer(t, mainDB, true)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, overrideStoredSystemConfig())
	assertRuntimeOCRMaxFileSize(t, 60)
}

func TestConfigEnvRestartWithOverrideClearsBlankVariables(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, overrideConfigEnv)
	startConfigEnvTestServer(t, mainDB, true)

	for name := range overrideConfigEnv {
		t.Setenv(name, "")
	}
	restartConfigEnvTestServer(t, mainDB, true)

	// a blank mailer port and upload limit clear the stored values to the defaults
	want := defaultStoredSystemConfig()
	// a blank OCR limit is invalid and stores the default
	want.OcrMaxFileSizeMib = ocrutil.DefaultMaxFileSizeMiB
	assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), want)
	assertRuntimeOCRMaxFileSize(t, ocrutil.DefaultMaxFileSizeMiB)
}

func TestConfigEnvRestartWithOverrideInvalidOCRMaxFileSizeStoresDefault(t *testing.T) {
	for _, value := range []string{"abc", "0", "-5"} {
		t.Run(value, func(t *testing.T) {
			metaPath, isStartupProcess := runStartupProcess(t, "")
			if !isStartupProcess {
				return
			}

			mainDB := openConfigEnvTestMainDB(t, metaPath)
			setConfigEnv(t, firstBootConfigEnv)
			startConfigEnvTestServer(t, mainDB, false)

			t.Setenv(ocrutil.MaxFileSizeMiBEnvVar, value)
			restartConfigEnvTestServer(t, mainDB, true)

			want := firstBootStoredSystemConfig()
			want.OcrMaxFileSizeMib = ocrutil.DefaultMaxFileSizeMiB
			assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), want)
		})
	}
}

func TestConfigEnvRestartWithOverrideUploadMaxFileSizeZeroIsStored(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, firstBootConfigEnv)
	startConfigEnvTestServer(t, mainDB, true)

	t.Setenv("SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB", "0")
	restartConfigEnvTestServer(t, mainDB, true)

	want := firstBootStoredSystemConfig()
	want.MaxUploadSizeMib = 0
	assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), want)
}

// The override copies TLS values before the main identity is available, because TLS is needed
// to serve the maintenance page, and all other values only after it, because encrypted columns
// cannot be read or written without it.
func TestConfigEnvOverrideAppliesTLSBeforeIdentityAndOthersAfter(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	ctx := context.Background()
	mainDB := openConfigEnvTestMainDB(t, metaPath)
	setConfigEnv(t, firstBootConfigEnv)
	startConfigEnvTestServer(t, mainDB, false)

	setConfigEnv(t, overrideConfigEnv)
	encryptor.NilableX25519MainIdentity = nil
	serverx := &Server{}

	serverx.initializeMainConfig(ctx, mainDB, true)
	bootstrapConfig := serverx.loadBootstrapSystemConfig(ctx, mainDB)

	if encryptor.NilableX25519MainIdentity != nil {
		t.Fatal("expected no main identity before ensureMainIdentity")
	}
	wantBootstrap := overrideStoredSystemConfig()
	gotBootstrap := storedSystemConfig{
		TLSEnableAutocert:     bootstrapConfig.TLSEnableAutocert,
		TLSCertFilepath:       bootstrapConfig.TLSCertFilepath,
		TLSPrivateKeyFilepath: bootstrapConfig.TLSPrivateKeyFilepath,
		TLSAutocertEmail:      bootstrapConfig.TLSAutocertEmail,
		TLSAutocertHosts:      bootstrapConfig.TLSAutocertHosts,
		// not selected by the bootstrap query
		MailerHost: bootstrapConfig.MailerHost,
	}
	assertStoredSystemConfig(t, gotBootstrap, storedSystemConfig{
		TLSEnableAutocert:     wantBootstrap.TLSEnableAutocert,
		TLSCertFilepath:       wantBootstrap.TLSCertFilepath,
		TLSPrivateKeyFilepath: wantBootstrap.TLSPrivateKeyFilepath,
		TLSAutocertEmail:      wantBootstrap.TLSAutocertEmail,
		TLSAutocertHosts:      wantBootstrap.TLSAutocertHosts,
	})

	if _, err := serverx.ensureMainIdentity(
		mainDB,
		nil,
		nil,
		bootstrapConfig,
		nil,
		false,
		nil,
	); err != nil {
		t.Fatal(err)
	}

	afterTLS := firstBootStoredSystemConfig()
	afterTLS.TLSEnableAutocert = wantBootstrap.TLSEnableAutocert
	afterTLS.TLSCertFilepath = wantBootstrap.TLSCertFilepath
	afterTLS.TLSPrivateKeyFilepath = wantBootstrap.TLSPrivateKeyFilepath
	afterTLS.TLSAutocertEmail = wantBootstrap.TLSAutocertEmail
	afterTLS.TLSAutocertHosts = wantBootstrap.TLSAutocertHosts
	assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), afterTLS)

	serverx.applyOverrideDBConfigAfterIdentity(ctx, mainDB, true)

	stored := readStoredSystemConfig(t, mainDB, metaPath)
	assertStoredSystemConfig(t, stored, overrideStoredSystemConfig())
}

// Empty autocert hosts, for example from a trailing comma, are not stored, on first boot as
// well as on override. Non-empty hosts are stored as given.
func TestConfigEnvAutocertHostsSkipEmptyEntries(t *testing.T) {
	metaPath, isStartupProcess := runStartupProcess(t, "")
	if !isStartupProcess {
		return
	}

	mainDB := openConfigEnvTestMainDB(t, metaPath)
	t.Setenv("SIMPLEDMS_TLS_AUTOCERT_HOSTS", "a.example,, www.a.example,")
	startConfigEnvTestServer(t, mainDB, false)
	assertStoredAutocertHosts(t, mainDB, metaPath, []string{"a.example", " www.a.example"})

	t.Setenv("SIMPLEDMS_TLS_AUTOCERT_HOSTS", ",b.example,")
	restartConfigEnvTestServer(t, mainDB, true)
	assertStoredAutocertHosts(t, mainDB, metaPath, []string{"b.example"})
}

func TestConfigEnvInvalidVariablesStopStartup(t *testing.T) {
	testCases := []struct {
		name             string
		variable         string
		value            string
		isFirstBoot      bool
		overrideDBConfig bool
		message          string
	}{
		{
			name:        "first_boot_mailer_port",
			variable:    "SIMPLEDMS_MAILER_PORT",
			value:       "abc",
			isFirstBoot: true,
			message:     `strconv.Atoi: parsing "abc": invalid syntax`,
		},
		{
			name:             "override_mailer_port",
			variable:         "SIMPLEDMS_MAILER_PORT",
			value:            "abc",
			overrideDBConfig: true,
			message:          `strconv.Atoi: parsing "abc": invalid syntax`,
		},
		{
			name:        "first_boot_upload_max_file_size",
			variable:    "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB",
			value:       "abc",
			isFirstBoot: true,
			message:     `strconv.ParseInt: parsing "abc": invalid syntax`,
		},
		{
			name:        "first_boot_negative_upload_max_file_size",
			variable:    "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB",
			value:       "-1",
			isFirstBoot: true,
			message:     "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB must be greater than or equal to 0",
		},
		{
			name:             "override_upload_max_file_size",
			variable:         "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB",
			value:            "abc",
			overrideDBConfig: true,
			message:          `strconv.ParseInt: parsing "abc": invalid syntax`,
		},
		{
			name:             "override_negative_upload_max_file_size",
			variable:         "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB",
			value:            "-1",
			overrideDBConfig: true,
			message:          "SIMPLEDMS_UPLOAD_MAX_FILE_SIZE_MIB must be greater than or equal to 0",
		},
		{
			name:        "allow_insecure_cookies",
			variable:    "SIMPLEDMS_ALLOW_INSECURE_COOKIES",
			value:       "yes",
			isFirstBoot: true,
			message:     `strconv.ParseBool: parsing "yes": invalid syntax`,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			metaPath, isStartupProcess := runStartupProcess(t, testCase.message)
			if !isStartupProcess {
				return
			}

			mainDB := openConfigEnvTestMainDB(t, metaPath)
			if !testCase.isFirstBoot {
				startConfigEnvTestServer(t, mainDB, false)
			}

			t.Setenv(testCase.variable, testCase.value)
			if testCase.isFirstBoot {
				startConfigEnvTestServer(t, mainDB, testCase.overrideDBConfig)
			} else {
				restartConfigEnvTestServer(t, mainDB, testCase.overrideDBConfig)
			}
		})
	}
}

// A stop in the override after the identity leaves that override unsaved, while the TLS
// override before the identity is already saved.
func TestConfigEnvInvalidOverrideKeepsOnlyTLSOverride(t *testing.T) {
	const message = `strconv.Atoi: parsing "abc": invalid syntax`
	metaPath, isStartupProcess := runStartupProcess(t, message)
	if isStartupProcess {
		mainDB := openConfigEnvTestMainDB(t, metaPath)
		setConfigEnv(t, firstBootConfigEnv)
		startConfigEnvTestServer(t, mainDB, false)

		setConfigEnv(t, overrideConfigEnv)
		t.Setenv("SIMPLEDMS_MAILER_PORT", "abc")
		restartConfigEnvTestServer(t, mainDB, true)
		return
	}

	clearMainIdentity(t)
	unsetSimpleDMSEnv(t)
	mainDB := openConfigEnvTestMainDB(t, metaPath)
	loadMainIdentityFromStoredConfig(t, mainDB)

	want := firstBootStoredSystemConfig()
	wantTLS := overrideStoredSystemConfig()
	want.TLSEnableAutocert = wantTLS.TLSEnableAutocert
	want.TLSCertFilepath = wantTLS.TLSCertFilepath
	want.TLSPrivateKeyFilepath = wantTLS.TLSPrivateKeyFilepath
	want.TLSAutocertEmail = wantTLS.TLSAutocertEmail
	want.TLSAutocertHosts = wantTLS.TLSAutocertHosts
	assertStoredSystemConfig(t, readStoredSystemConfig(t, mainDB, metaPath), want)
}

// runStartupProcess runs the test t in a fresh process with a fresh meta path. In that process
// it returns the meta path and true. In the calling process it waits for the fresh process,
// fails t if the process did not pass (or, with a non-empty fatalMessage, did not stop with
// log.Fatalln and that message) and returns the meta path and false.
func runStartupProcess(t *testing.T, fatalMessage string) (string, bool) {
	t.Helper()

	if os.Getenv(startupProcessTestEnv) == t.Name() {
		metaPath := os.Getenv(startupProcessMetaPathEnv)
		clearMainIdentity(t)
		unsetSimpleDMSEnv(t)
		return metaPath, true
	}

	metaPath := t.TempDir()
	runPattern := make([]string, 0)
	for _, part := range strings.Split(t.Name(), "/") {
		runPattern = append(runPattern, "^"+regexp.QuoteMeta(part)+"$")
	}
	cmd := exec.Command(os.Args[0], "-test.run="+strings.Join(runPattern, "/"), "-test.count=1")
	cmd.Env = append(
		os.Environ(),
		startupProcessTestEnv+"="+t.Name(),
		startupProcessMetaPathEnv+"="+metaPath,
	)
	outputBytes, err := cmd.CombinedOutput()
	output := string(outputBytes)

	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run startup process: %v", err)
		}
		exitCode = exitErr.ExitCode()
	}

	if fatalMessage == "" {
		if exitCode != 0 || !passLinePattern.MatchString(output) ||
			strings.Contains(output, "no tests to run") {
			t.Fatalf("startup process failed with exit code %d:\n%s", exitCode, output)
		}
		return metaPath, false
	}

	hasFinished := strings.Contains(output, "--- FAIL") || passLinePattern.MatchString(output)
	if exitCode != 1 || hasFinished || !strings.Contains(output, fatalMessage) {
		t.Fatalf(
			"expected startup process to stop with %q, got exit code %d:\n%s",
			fatalMessage,
			exitCode,
			output,
		)
	}
	return metaPath, false
}

func openConfigEnvTestMainDB(t *testing.T, metaPath string) *sqlx.MainDB {
	t.Helper()

	migrationsMainFS, err := migratemain.NewMigrationsMainFS()
	if err != nil {
		t.Fatal(err)
	}
	mainDB := dbMigrationsMainDB(false, metaPath, migrationsMainFS)
	t.Cleanup(func() {
		if err := mainDB.Close(); err != nil {
			t.Errorf("close main db: %v", err)
		}
	})
	return mainDB
}

// startConfigEnvTestServer runs the config steps of Server.Prepare in its order.
func startConfigEnvTestServer(
	t *testing.T,
	mainDB *sqlx.MainDB,
	overrideDBConfig bool,
) (*entmain.SystemConfig, *systemconfigmodel.SystemConfig) {
	t.Helper()

	ctx := context.Background()
	serverx := &Server{}
	serverx.initializeMainConfig(ctx, mainDB, overrideDBConfig)
	bootstrapConfig := serverx.loadBootstrapSystemConfig(ctx, mainDB)
	if _, err := serverx.ensureMainIdentity(
		mainDB,
		nil,
		nil,
		bootstrapConfig,
		nil,
		false,
		nil,
	); err != nil {
		t.Fatal(err)
	}
	serverx.applyOverrideDBConfigAfterIdentity(ctx, mainDB, overrideDBConfig)
	return serverx.loadRuntimeSystemConfig(ctx, mainDB)
}

// restartConfigEnvTestServer starts again on an existing config, without the main identity in
// memory, as a new server process would.
func restartConfigEnvTestServer(
	t *testing.T,
	mainDB *sqlx.MainDB,
	overrideDBConfig bool,
) (*entmain.SystemConfig, *systemconfigmodel.SystemConfig) {
	t.Helper()

	encryptor.NilableX25519MainIdentity = nil
	return startConfigEnvTestServer(t, mainDB, overrideDBConfig)
}

func setConfigEnv(t *testing.T, env map[string]string) {
	t.Helper()

	for name, value := range env {
		t.Setenv(name, value)
	}
}

func unsetConfigEnv(t *testing.T, name string) {
	t.Helper()

	// t.Setenv restores the original value after the test
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func loadMainIdentityFromStoredConfig(t *testing.T, mainDB *sqlx.MainDB) {
	t.Helper()

	configx := mainDB.ReadOnlyConn.SystemConfig.Query().
		Select(systemconfig.FieldX25519Identity).
		FirstX(context.Background())
	identity, err := age.ParseX25519Identity(string(configx.X25519Identity))
	if err != nil {
		t.Fatal(err)
	}
	encryptor.NilableX25519MainIdentity = identity
}

func readStoredSystemConfig(
	t *testing.T,
	mainDB *sqlx.MainDB,
	metaPath string,
) storedSystemConfig {
	t.Helper()

	ctx := context.Background()
	configx := mainDB.ReadOnlyConn.SystemConfig.Query().FirstX(ctx)
	stored := storedSystemConfig{
		RowCount:      mainDB.ReadOnlyConn.SystemConfig.Query().CountX(ctx),
		IsInitialized: configx.InitializedAt != nil,
		IsIdentityTheMainIdentity: encryptor.NilableX25519MainIdentity != nil &&
			string(configx.X25519Identity) == encryptor.NilableX25519MainIdentity.String(),
		IsIdentityEncryptedWithPassphrase: configx.IsIdentityEncryptedWithPassphrase,
		S3Endpoint:                        configx.S3Endpoint,
		S3AccessKeyID:                     configx.S3AccessKeyID,
		S3SecretAccessKey:                 configx.S3SecretAccessKey.String(),
		S3BucketName:                      configx.S3BucketName,
		S3UseSsl:                          configx.S3UseSsl,
		TLSEnableAutocert:                 configx.TLSEnableAutocert,
		TLSCertFilepath:                   configx.TLSCertFilepath,
		TLSPrivateKeyFilepath:             configx.TLSPrivateKeyFilepath,
		TLSAutocertEmail:                  configx.TLSAutocertEmail,
		TLSAutocertHosts:                  configx.TLSAutocertHosts,
		MailerHost:                        configx.MailerHost,
		MailerPort:                        configx.MailerPort,
		MailerUsername:                    configx.MailerUsername,
		MailerPassword:                    configx.MailerPassword.String(),
		MailerFrom:                        configx.MailerFrom,
		MailerInsecureSkipVerify:          configx.MailerInsecureSkipVerify,
		MailerUseImplicitSslTLS:           configx.MailerUseImplicitSslTLS,
		TurnstileSiteKey:                  configx.TurnstileSiteKey,
		TurnstileSecret:                   configx.TurnstileSecret.String(),
		OcrTikaURL:                        configx.OcrTikaURL,
		OcrXbergURL:                       configx.OcrXbergURL,
		GotenbergURL:                      configx.GotenbergURL,
		OcrMaxFileSizeMib:                 configx.OcrMaxFileSizeMib,
		MaxUploadSizeMib:                  configx.MaxUploadSizeMib,
	}

	// NULL and an encrypted empty value read back the same through ent
	rawDB, err := sql.Open("sqlite3", "file:"+filepath.Join(metaPath, "main.sqlite3")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rawDB.Close(); err != nil {
			t.Errorf("close raw main db: %v", err)
		}
	}()
	err = rawDB.QueryRowContext(
		ctx,
		"SELECT mailer_password IS NULL, turnstile_site_key IS NULL, turnstile_secret IS NULL, "+
			"ocr_xberg_url IS NULL FROM system_configs WHERE id = ?",
		configx.ID,
	).Scan(
		&stored.IsMailerPasswordNull,
		&stored.IsTurnstileSiteKeyNull,
		&stored.IsTurnstileSecretNull,
		&stored.IsOcrXbergURLNull,
	)
	if err != nil {
		t.Fatal(err)
	}

	return stored
}

func assertStoredSystemConfig(t *testing.T, got, want storedSystemConfig) {
	t.Helper()

	gotValue := reflect.ValueOf(got)
	wantValue := reflect.ValueOf(want)
	for i := range gotValue.NumField() {
		gotField := gotValue.Field(i).Interface()
		wantField := wantValue.Field(i).Interface()
		if !reflect.DeepEqual(gotField, wantField) {
			t.Errorf(
				"%s: got %#v, want %#v",
				gotValue.Type().Field(i).Name,
				gotField,
				wantField,
			)
		}
	}
}

func assertStoredAutocertHosts(t *testing.T, mainDB *sqlx.MainDB, metaPath string, want []string) {
	t.Helper()

	got := readStoredSystemConfig(t, mainDB, metaPath).TLSAutocertHosts
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TLSAutocertHosts: got %#v, want %#v", got, want)
	}
}

func assertRuntimeOCRMaxFileSize(t *testing.T, want int64) {
	t.Helper()

	if got := ocrutil.MaxFileSizeMiB(); got != want {
		t.Errorf("runtime OCR max file size: got %d, want %d", got, want)
	}
}

func assertRuntimeSystemConfig(
	t *testing.T,
	runtimeConfig *systemconfigmodel.SystemConfig,
	allowInsecureCookies bool,
	publicOrigin string,
	webauthnRPID string,
	webauthnRPName string,
) {
	t.Helper()

	if got := runtimeConfig.AllowInsecureCookies(); got != allowInsecureCookies {
		t.Errorf("allow insecure cookies: got %t, want %t", got, allowInsecureCookies)
	}
	if got := runtimeConfig.PublicOrigin(); got != publicOrigin {
		t.Errorf("public origin: got %q, want %q", got, publicOrigin)
	}
	if got := runtimeConfig.WebAuthnRPID(); got != webauthnRPID {
		t.Errorf("WebAuthn RP ID: got %q, want %q", got, webauthnRPID)
	}
	if got := runtimeConfig.WebAuthnRPName(); got != webauthnRPName {
		t.Errorf("WebAuthn RP name: got %q, want %q", got, webauthnRPName)
	}
}
