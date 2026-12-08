# rivet

Simple PaaS to host apps.

## End-to-end tests

These build the rivet binary and run it the way a user does: a config file
on disk, a real process, real signals and real HTTP.

```sh
go test -tags e2e ./e2e
```
