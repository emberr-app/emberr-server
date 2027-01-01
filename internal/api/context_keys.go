package api

type contextKey int

const (
	signedInAccountIDKey contextKey = iota
	clientAddressKey
)
