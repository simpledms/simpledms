package auth

// SignInMethod is how an account proved its identity.
type SignInMethod int

const (
	SignInMethodPassword SignInMethod = iota
	SignInMethodPasskey
	SignInMethodBackupCode
	SignInMethodSSO
)
