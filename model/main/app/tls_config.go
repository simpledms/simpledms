package app

type TLSConfig struct {
	TLSEnableAutocert     bool
	TLSCertFilepath       string
	TLSPrivateKeyFilepath string
	TLSAutocertEmail      string
	TLSAutocertHosts      []string
}
