package common

import (
	"sync/atomic"

	"github.com/simpledms/simpledms/model/main/account"
	systemconfigmodel "github.com/simpledms/simpledms/model/main/systemconfig"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/pluginx"
	"github.com/simpledms/simpledms/ui"
)

// TODO move to internal? was not possible because of circular deps...
type Infra struct {
	renderer                             *ui.Renderer
	metaPath                             string
	fileSystem                           *filesystem.S3FileSystem // TODO is this a good location?
	FileRepo                             *FileRepository
	pluginRegistry                       *pluginx.Registry
	manageTenantsDeleteTenantCmdEndpoint string
	manageTenantsDownloadBackupEndpoint  string
	systemConfig                         *systemconfigmodel.SystemConfig
	systemStatusLevel                    atomic.Int64
	identityConfirmationRateLimiter      *account.RequestRateLimiter
	passkeyResponseLimiter               *account.RequestRateLimiter
	// no minio.Client, seems to risky for misuse; inject on demand
	// same is true for db clients
}

func NewInfra(
	renderer *ui.Renderer,
	metaPath string,
	fileSystem *filesystem.S3FileSystem,
	fileRepo *FileRepository,
	pluginRegistry *pluginx.Registry,
	systemConfig *systemconfigmodel.SystemConfig,
) *Infra {
	return &Infra{
		renderer:                             renderer,
		metaPath:                             metaPath,
		fileSystem:                           fileSystem,
		FileRepo:                             fileRepo,
		pluginRegistry:                       pluginRegistry,
		manageTenantsDeleteTenantCmdEndpoint: "",
		manageTenantsDownloadBackupEndpoint:  "",
		systemConfig:                         systemConfig,
		identityConfirmationRateLimiter:      account.NewRequestRateLimiter(),
		passkeyResponseLimiter:               account.NewRequestRateLimiter(),
	}
}

func (qq *Infra) Renderer() *ui.Renderer {
	return qq.renderer
}

func (qq *Infra) MetaPath() string {
	return qq.metaPath
}

func (qq *Infra) FileSystem() *filesystem.S3FileSystem {
	return qq.fileSystem
}

func (qq *Infra) SystemConfig() *systemconfigmodel.SystemConfig {
	return qq.systemConfig
}

// SystemStatusLevel reports the level of the latest system status check. It is OK until the
// status page is opened, because the check inspects the request to that page.
func (qq *Infra) SystemStatusLevel() systemstatus.StatusLevel {
	return systemstatus.StatusLevel(qq.systemStatusLevel.Load())
}

func (qq *Infra) SetSystemStatusLevel(level systemstatus.StatusLevel) {
	qq.systemStatusLevel.Store(int64(level))
}

// IdentityConfirmationRateLimiter is shared, so that nobody can try out more passwords by switching
// between the commands that ask for one.
func (qq *Infra) IdentityConfirmationRateLimiter() *account.RequestRateLimiter {
	return qq.identityConfirmationRateLimiter
}

// PasskeyResponseLimiter is shared, so that a passkey response works only once for signing in and
// for confirming the identity.
func (qq *Infra) PasskeyResponseLimiter() *account.RequestRateLimiter {
	return qq.passkeyResponseLimiter
}

func (qq *Infra) PluginRegistry() *pluginx.Registry {
	return qq.pluginRegistry
}

func (qq *Infra) ManageTenantsDeleteTenantCmdEndpoint() string {
	return qq.manageTenantsDeleteTenantCmdEndpoint
}

func (qq *Infra) SetManageTenantsDeleteTenantCmdEndpoint(endpoint string) {
	qq.manageTenantsDeleteTenantCmdEndpoint = endpoint
}

func (qq *Infra) ManageTenantsDownloadBackupEndpoint() string {
	return qq.manageTenantsDownloadBackupEndpoint
}

func (qq *Infra) SetManageTenantsDownloadBackupEndpoint(endpoint string) {
	qq.manageTenantsDownloadBackupEndpoint = endpoint
}
