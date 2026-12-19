package gid

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/divijg19/Keen/internal/account"
)

// accountConflictExit distinguishes a strict profile conflict from a generic
// resolution failure. The gh wrapper refuses on it instead of falling back.
const accountConflictExit = 3

// runAccount renders the resolved account for dir. The porcelain line is a
// stable contract for scripts: PROFILE<TAB>SSH_HOST<TAB>GH_CONFIG_DIR<TAB>ORIGIN.
func runAccount(dir string, inv invocation, out, errOut io.Writer) int {
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			_, _ = fmt.Fprintf(errOut, "gid account: %v\n", err)
			return 1
		}
	}
	res, err := account.New(dir).Resolve(inv.target)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "gid account: %v\n", err)
		var conflict *account.ConflictError
		if errors.As(err, &conflict) {
			return accountConflictExit
		}
		return 1
	}
	if inv.porcelain {
		_, _ = fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", res.Profile, res.SSHHost, res.GHConfigDir, res.Origin)
		return 0
	}
	r := newRenderer(out)
	r.heading("GID · Account")
	fields := []string{"Profile", res.Profile, "SSH host", res.SSHHost}
	if res.GHConfigDir != "" {
		fields = append(fields, "GH config", shortPath(res.GHConfigDir))
	}
	fields = append(fields, "Source", displayOrigin(res.Origin))
	r.fields(2, 12, fields...)
	return 0
}
