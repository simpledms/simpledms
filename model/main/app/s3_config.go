package app

type S3Config struct {
	S3Endpoint        string `validate:"required"`
	S3AccessKeyID     string `validate:"required"`
	S3SecretAccessKey string `validate:"required"`
	S3BucketName      string `validate:"required"`
	S3UseSSL          bool   // only allowed in dev...
}
