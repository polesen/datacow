# TLS test fixture

A throwaway CA and server certificate for the `postgres-tls` service in
`docker-compose.dev.yml`. Nothing here is trusted by anything outside the test
suite, and the CA key is deliberately not committed.

- `ca.crt` signs `server.crt`.
- `wrong-ca.crt` is an unrelated CA used to prove verification fails.
- `server.crt` is valid for `localhost` and `127.0.0.1`.
- `server.key` is the server's private key. It is world-readable because Postgres
  in the container runs as a different user; the compose command copies it to
  `/tmp` and narrows the mode before starting the server.

To regenerate, replace all three files together:

```bash
openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.crt -days 8250 \
  -subj "/CN=datacow test CA" -addext "basicConstraints=critical,CA:TRUE"
openssl req -newkey rsa:2048 -nodes -keyout server.key -out server.csr \
  -subj "/CN=localhost"
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
  -out server.crt -days 8250 \
  -extfile <(printf "subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth")
rm server.csr ca.key
```
