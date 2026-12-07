package app

type MailerConfig struct {
	MailerHost               string `validate:"required"`
	MailerPort               int    `validate:"required"`
	MailerUsername           string `validate:"required"`
	MailerPassword           string `validate:"required"`
	MailerFrom               string `validate:"required"`
	MailerInsecureSkipVerify bool
	MailerUseImplicitSSLTLS  bool
}
