# Argon2id password hashes

`Hash` produces a PHC encoded string containing the Argon2id version, cost
parameters, a fresh 16 byte random salt, and a 32 byte derived hash. Store the
entire string. `Verify` reads those parameters and compares the derived hash in
constant time.

```go
encoded, err := argon2id.Hash(password)
if err != nil {
	return err
}

matches, err := argon2id.Verify(candidate, encoded)
if err != nil {
	return err
}
if !matches {
	// Reject the credentials.
}
```

Defaults are 19 MiB of memory, 2 iterations, and 1 lane. The package rejects
oversized passwords and encoded hashes, malformed PHC strings, and cost values
that exceed its verification limits. Tune the hash cost against the deployment's
authentication load before using it in production. Apply request rate limits at
the authentication boundary. This package does not set password policy or store
hashes for users.
