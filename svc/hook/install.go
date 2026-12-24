package hook

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	hooktpl "github.com/bizshuk/sessiond/config/template"
)

// installScript renders config/template/hooks/<name>.sh and writes it to opts.Dir. about describes
// how to use the script, given its path.
func installScript(name string, opts InstallOptions, about func(path string) string) error {
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if strings.Contains(opts.Command, "\n") {
		return fmt.Errorf("command must be a single line")
	}
	bin := opts.Binary
	if bin == "" {
		path, err := os.Executable()
		if err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		bin = path
	}
	if opts.Dir == "" {
		return fmt.Errorf("hook script directory is empty")
	}
	body, err := hooktpl.Render(name+".sh", map[string]string{"Command": opts.Command, "Binary": shellQuote(bin)})
	if err != nil {
		return err
	}
	path := filepath.Join(opts.Dir, name+".sh")
	fmt.Fprintf(opts.Stdout, "%s\n  script: %s\n%s", name, path, about(path))
	existing, readErr := os.ReadFile(path)
	if readErr == nil && string(existing) == body {
		fmt.Fprintln(opts.Stdout, "  status: already installed")
		return nil
	}
	if !opts.Apply {
		fmt.Fprintln(opts.Stdout, "  status: would write (dry-run)")
		return nil
	}
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		return err
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	fmt.Fprintln(opts.Stdout, "  status: written")
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
