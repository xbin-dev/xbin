package deployments

import "github.com/xbin-dev/xbin/test/gitenv"

// The git this package's tests run reads none of the developer's
// configuration and no GIT_* of the caller's (test/gitenv): a global
// pre-commit hook or commit.gpgsign failed their commits.
func init() { gitenv.Isolate() }
