package dto

import (
	"strconv"
	"time"
)

type RuntimeCtx struct {
	AllowPersistentSecrets       bool
	ClientCredentialSources      string
	AllowSecretDereference       bool
	AllowRemoteNativeQuery       bool
	AccessConfigFile             string
	Governance                   string
	LocalReader                  bool
	APIRequestTimeout            int
	AuthRaw                      string
	CABundle                     string
	AllowInsecure                bool
	CacheKeyCount                int
	CacheTTL                     int
	ConfigFilePath               string
	CPUProfile                   string
	CSVHeadersDisable            bool
	Delimiter                    string
	DryRunFlag                   bool
	ErrorPresentation            string
	ExecutionConcurrencyLimit    int
	RecursiveMaxRequests         int
	UnionConcurrencyLimit        int
	HTTPLogEnabled               bool
	HTTPCredentialDestinations   string
	HTTPServerVariablePolicy     string
	HTTPMaxResponseBytes         int
	HTTPMaxResults               int
	HTTPPageLimit                int
	HTTPProxyHost                string
	HTTPProxyPassword            string
	HTTPProxyPort                int
	HTTPProxyScheme              string
	HTTPProxyUser                string
	IndirectDepthMax             int
	InfilePath                   string
	LogLevelStr                  string
	OutfilePath                  string
	ErrfilePath                  string
	OutputFormat                 string
	PartialResults               string
	ApplicationFilesRootPath     string
	ApplicationFilesRootPathMode uint32
	PGSrvAddress                 string
	PGSrvLogLevel                string
	PGSrvPort                    int
	PGSrvRawTLSCfg               string
	PGSrvRawSrvCfg               string
	PGSrvIsDebugNoticesEnabled   bool
	PGSrvMaxConnections          int
	PGSrvHandshakeTimeout        time.Duration
	PGSrvIdleTimeout             time.Duration
	PGSrvStatementTimeout        time.Duration
	ExportAlias                  string
	ProviderStr                  string
	RegistryRaw                  string
	SessionCtxRaw                string
	SQLBackendCfgRaw             string
	DBInternalCfgRaw             string
	NamespaceCfgRaw              string
	StoreTxnCfgRaw               string
	GCCfgRaw                     string
	UpstreamErrorCfgRaw          string
	StrictUpstreamErrors         bool
	QueryCacheSize               int
	TemplateCtxFilePath          string
	TestWithoutAPICalls          bool
	UseNonPreferredAPIs          bool
	VarList                      []string
	VerboseFlag                  bool
	ViperCfgFileName             string
	CLIPayload                   string
	CLIPayloadType               string
	CLIParameters                string
	CLIProvFilePath              string
	CLISvcFilePath               string
	CLIProviderName              string
	CLIResourceStr               string
	CLIMethodName                string
	CLISchemaDir                 string
	CLISkipSchemaValidation      bool
	CLIRewriteURL                string
	CLIMockOutputDir             string
	CLIMockExpectationDir        string
	CLIMockQueryDir              string
	CLIProviderOut               string
	CLIClosureOutputDir          string
	CLIStdoutFile                string
	CLIStderrFile                string
}

func setInt(iPtr *int, val string) error {
	i, err := strconv.Atoi(val)
	if err == nil {
		*iPtr = i
	}
	return err
}

func setUint32(uPtr *uint32, val string) error {
	ui, err := strconv.ParseUint(val, 10, 32)
	if err == nil {
		*uPtr = uint32(ui)
	}
	return err
}

func setBool(bPtr *bool, val string) error {
	b, err := strconv.ParseBool(val)
	if err == nil {
		*bPtr = b
	}
	return err
}

func setDuration(dPtr *time.Duration, val string) error {
	d, err := time.ParseDuration(val)
	if err == nil {
		*dPtr = d
	}
	return err
}

//nolint:funlen,gocyclo,cyclop // pretty much boileplate
func (rc *RuntimeCtx) Set(key string, val string) error {
	var retVal error
	switch key {
	case APIRequestTimeoutKey:
		retVal = setInt(&rc.APIRequestTimeout, val)
	case AuthCtxKey:
		rc.AuthRaw = val
	case CABundleKey:
		rc.CABundle = val
	case CacheKeyCountKey:
		retVal = setInt(&rc.CacheKeyCount, val)
	case CacheTTLKey:
		retVal = setInt(&rc.CacheTTL, val)
	case ColorSchemeKey: // deprecated
	case ConfigFilePathKey:
		rc.ConfigFilePath = val
	case CPUProfileKey:
		rc.CPUProfile = val
	case CSVHeadersDisableKey:
		retVal = setBool(&rc.CSVHeadersDisable, val)
	case SQLBackendCfgRawKey:
		rc.SQLBackendCfgRaw = val
	case DBInternalCfgRawKey:
		rc.DBInternalCfgRaw = val
	case DelimiterKey:
		rc.Delimiter = val
	case DryRunFlagKey:
		retVal = setBool(&rc.DryRunFlag, val)
	case ErrorPresentationKey:
		rc.ErrorPresentation = val
	case ExecutionConcurrencyLimitKey:
		retVal = setInt(&rc.ExecutionConcurrencyLimit, val)
	case RecursiveMaxRequestsKey:
		retVal = setInt(&rc.RecursiveMaxRequests, val)
	case UnionConcurrencyLimitKey:
		retVal = setInt(&rc.UnionConcurrencyLimit, val)
	case HTTPLogEnabledKey:
		retVal = setBool(&rc.HTTPLogEnabled, val)
	case HTTPCredentialDestinationsKey:
		rc.HTTPCredentialDestinations = val
	case HTTPServerVariablePolicyKey:
		rc.HTTPServerVariablePolicy = val
	case HTTPMaxResponseBytesKey:
		retVal = setInt(&rc.HTTPMaxResponseBytes, val)
	case HTTPMaxResultsKey:
		retVal = setInt(&rc.HTTPMaxResults, val)
	case HTTPPAgeLimitKey:
		retVal = setInt(&rc.HTTPPageLimit, val)
	case HTTPProxyHostKey:
		rc.HTTPProxyHost = val
	case HTTPProxyPasswordKey:
		rc.HTTPProxyPassword = val
	case HTTPProxyPortKey:
		retVal = setInt(&rc.HTTPProxyPort, val)
	case IndirectDepthMaxKey:
		retVal = setInt(&rc.IndirectDepthMax, val)
	case DataflowComponentsMaxKey, DataflowDependencyMaxKey: // deprecated
		_, retVal = strconv.Atoi(val)
	case HTTPProxySchemeKey:
		rc.HTTPProxyScheme = val
	case HTTPProxyUserKey:
		rc.HTTPProxyUser = val
	case InfilePathKey:
		rc.InfilePath = val
	case LogLevelStrKey:
		rc.LogLevelStr = val
	case NamespaceCfgRawKey:
		rc.NamespaceCfgRaw = val
	case StoreTxnCfgRawKey:
		rc.StoreTxnCfgRaw = val
	case GCCfgRawKey:
		rc.GCCfgRaw = val
	case UpstreamErrorCfgRawKey:
		rc.UpstreamErrorCfgRaw = val
	case OutfilePathKey:
		rc.OutfilePath = val
	case ErrfilePathKey:
		rc.ErrfilePath = val
	case OutputFormatKey:
		rc.OutputFormat = val
	case PartialResultsKey:
		rc.PartialResults = val
	case ApplicationFilesRootPathKey:
		rc.ApplicationFilesRootPath = val
	case ApplicationFilesRootPathModeKey:
		retVal = setUint32(&rc.ApplicationFilesRootPathMode, val)
	case PgSrvAddressKey:
		rc.PGSrvAddress = val
	case PgSrvLogLevelKey:
		rc.PGSrvLogLevel = val
	case ExportAliasKey:
		rc.ExportAlias = val
	case PgSrvPortKey:
		retVal = setInt(&rc.PGSrvPort, val)
	case PgSrvRawTLSCfgKey:
		rc.PGSrvRawTLSCfg = val
	case PgSrvRawSrvCfgKey:
		rc.PGSrvRawSrvCfg = val
	case PgSrvIsDebugNoticesEnabledKey:
		retVal = setBool(&rc.PGSrvIsDebugNoticesEnabled, val)
	case PgSrvMaxConnectionsKey:
		retVal = setInt(&rc.PGSrvMaxConnections, val)
	case PgSrvHandshakeTimeoutKey:
		retVal = setDuration(&rc.PGSrvHandshakeTimeout, val)
	case PgSrvIdleTimeoutKey:
		retVal = setDuration(&rc.PGSrvIdleTimeout, val)
	case PgSrvStatementTimeoutKey:
		retVal = setDuration(&rc.PGSrvStatementTimeout, val)
	case QueryCacheSizeKey:
		retVal = setInt(&rc.QueryCacheSize, val)
	case RegistryRawKey:
		rc.RegistryRaw = val
	case SessionCtxKey:
		rc.SessionCtxRaw = val
	case TemplateCtxFilePathKey:
		rc.TemplateCtxFilePath = val
	case TestWithoutAPICallsKey:
		retVal = setBool(&rc.TestWithoutAPICalls, val)
	case UseNonPreferredAPIsKEy:
		retVal = setBool(&rc.UseNonPreferredAPIs, val)
	case VarListKey:
		rc.VarList = append(rc.VarList, val)
	case VerboseFlagKey:
		retVal = setBool(&rc.VerboseFlag, val)
	case ViperCfgFileNameKey:
		rc.ViperCfgFileName = val
	case WorkOfflineKey: // deprecated
		_, retVal = strconv.ParseBool(val)
	}
	return retVal
}

func (rc RuntimeCtx) Copy() RuntimeCtx {
	return RuntimeCtx{
		AllowPersistentSecrets:  rc.AllowPersistentSecrets,
		ClientCredentialSources: rc.ClientCredentialSources,
		AllowSecretDereference:  rc.AllowSecretDereference,
		AllowRemoteNativeQuery:  rc.AllowRemoteNativeQuery,
		AccessConfigFile:        rc.AccessConfigFile,
		Governance:              rc.Governance, LocalReader: rc.LocalReader,
		APIRequestTimeout:            rc.APIRequestTimeout,
		AuthRaw:                      rc.AuthRaw,
		CABundle:                     rc.CABundle,
		AllowInsecure:                rc.AllowInsecure,
		CacheKeyCount:                rc.CacheKeyCount,
		CacheTTL:                     rc.CacheTTL,
		ConfigFilePath:               rc.ConfigFilePath,
		CPUProfile:                   rc.CPUProfile,
		CSVHeadersDisable:            rc.CSVHeadersDisable,
		Delimiter:                    rc.Delimiter,
		DryRunFlag:                   rc.DryRunFlag,
		ErrorPresentation:            rc.ErrorPresentation,
		ExecutionConcurrencyLimit:    rc.ExecutionConcurrencyLimit,
		RecursiveMaxRequests:         rc.RecursiveMaxRequests,
		UnionConcurrencyLimit:        rc.UnionConcurrencyLimit,
		HTTPLogEnabled:               rc.HTTPLogEnabled,
		HTTPCredentialDestinations:   rc.HTTPCredentialDestinations,
		HTTPServerVariablePolicy:     rc.HTTPServerVariablePolicy,
		HTTPMaxResponseBytes:         rc.HTTPMaxResponseBytes,
		HTTPMaxResults:               rc.HTTPMaxResults,
		HTTPPageLimit:                rc.HTTPPageLimit,
		HTTPProxyHost:                rc.HTTPProxyHost,
		HTTPProxyPassword:            rc.HTTPProxyPassword,
		HTTPProxyPort:                rc.HTTPProxyPort,
		HTTPProxyScheme:              rc.HTTPProxyScheme,
		HTTPProxyUser:                rc.HTTPProxyUser,
		IndirectDepthMax:             rc.IndirectDepthMax,
		InfilePath:                   rc.InfilePath,
		LogLevelStr:                  rc.LogLevelStr,
		OutfilePath:                  rc.OutfilePath,
		ErrfilePath:                  rc.ErrfilePath,
		OutputFormat:                 rc.OutputFormat,
		PartialResults:               rc.PartialResults,
		ApplicationFilesRootPath:     rc.ApplicationFilesRootPath,
		ApplicationFilesRootPathMode: rc.ApplicationFilesRootPathMode,
		PGSrvAddress:                 rc.PGSrvAddress,
		PGSrvLogLevel:                rc.PGSrvLogLevel,
		PGSrvPort:                    rc.PGSrvPort,
		PGSrvRawTLSCfg:               rc.PGSrvRawTLSCfg,
		PGSrvRawSrvCfg:               rc.PGSrvRawSrvCfg,
		PGSrvIsDebugNoticesEnabled:   rc.PGSrvIsDebugNoticesEnabled,
		PGSrvMaxConnections:          rc.PGSrvMaxConnections,
		PGSrvHandshakeTimeout:        rc.PGSrvHandshakeTimeout,
		PGSrvIdleTimeout:             rc.PGSrvIdleTimeout,
		PGSrvStatementTimeout:        rc.PGSrvStatementTimeout,
		ExportAlias:                  rc.ExportAlias,
		ProviderStr:                  rc.ProviderStr,
		RegistryRaw:                  rc.RegistryRaw,
		SessionCtxRaw:                rc.SessionCtxRaw,
		SQLBackendCfgRaw:             rc.SQLBackendCfgRaw,
		DBInternalCfgRaw:             rc.DBInternalCfgRaw,
		NamespaceCfgRaw:              rc.NamespaceCfgRaw,
		StoreTxnCfgRaw:               rc.StoreTxnCfgRaw,
		GCCfgRaw:                     rc.GCCfgRaw,
		UpstreamErrorCfgRaw:          rc.UpstreamErrorCfgRaw,
		StrictUpstreamErrors:         rc.StrictUpstreamErrors,
		QueryCacheSize:               rc.QueryCacheSize,
		TemplateCtxFilePath:          rc.TemplateCtxFilePath,
		TestWithoutAPICalls:          rc.TestWithoutAPICalls,
		UseNonPreferredAPIs:          rc.UseNonPreferredAPIs,
		VarList:                      rc.VarList,
		VerboseFlag:                  rc.VerboseFlag,
		ViperCfgFileName:             rc.ViperCfgFileName,
	}
}

func (rc RuntimeCtx) GetCABundle() string {
	return rc.CABundle
}

func (rc RuntimeCtx) GetHTTPProxyHost() string {
	return rc.HTTPProxyHost
}

func (rc RuntimeCtx) GetHTTPProxyUser() string {
	return rc.HTTPProxyUser
}

func (rc RuntimeCtx) GetHTTPProxyPassword() string {
	return rc.HTTPProxyPassword
}

func (rc RuntimeCtx) GetHTTPProxyPort() int {
	return rc.HTTPProxyPort
}

func (rc RuntimeCtx) GetHTTPProxyScheme() string {
	return rc.HTTPProxyScheme
}

func (rc RuntimeCtx) GetAPIRequestTimeout() int {
	return rc.APIRequestTimeout
}

func (rc RuntimeCtx) GetTLSAllowInsecure() bool {
	return rc.AllowInsecure
}
