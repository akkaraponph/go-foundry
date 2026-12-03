# JWT tokens

`Manager` issues and verifies HS256 tokens. The constructor requires a secret
with at least 32 random bytes, an issuer, an audience, and a lifetime between
1 second and 30 days. Keep the secret in a secret manager or environment
configuration; do not commit it or log it.

```go
manager, err := jwt.New(secret, "example", "example-api", 15*time.Minute)
if err != nil {
	return err
}
token, err := manager.Issue(userID)
if err != nil {
	return err
}
subject, err := manager.Verify(token)
if err != nil {
	// Reject the credentials.
}
```

`Issue` sets `iss`, `aud`, `sub`, `iat`, `nbf`, and `exp`. `Verify` requires the
expected issuer, audience, expiry, and HS256 signature. Tokens are bearer
credentials: only send them over TLS and avoid putting sensitive user data in
their claims. The caller remains responsible for storing and rotating signing
keys, revoking sessions, and enforcing authorization.
