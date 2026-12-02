package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/sys"
)

const headsPrefix = "refs/heads/"

// Branches lists the branch names of the repository, without refs/heads/.
func Branches(ctx context.Context, repoPath string) ([]string, error) {
	out, err := Run(ctx, repoPath, "for-each-ref", "--format=%(refname)", headsPrefix)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	var names []string
	for line := range strings.Lines(string(out)) {
		if b, ok := strings.CutPrefix(strings.TrimSpace(line), headsPrefix); ok && b != "" {
			names = append(names, b)
		}
	}
	return names, nil
}

// Head returns the ref HEAD points at, or "" when HEAD is detached.
func Head(ctx context.Context, repoPath string) (string, error) {
	out, err := Run(ctx, repoPath, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		var ee *sys.ExitError
		if errors.As(err, &ee) && ee.Code == 1 {
			return "", nil
		}
		return "", fmt.Errorf("read HEAD: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// SetHead points HEAD at refs/heads/<branch>, which may not exist yet.
func SetHead(ctx context.Context, repoPath, branch string) error {
	if err := ValidateBranchName(branch); err != nil {
		return err
	}
	if _, err := Run(ctx, repoPath, "symbolic-ref", "HEAD", headsPrefix+branch); err != nil {
		return fmt.Errorf("set HEAD: %w", err)
	}
	return nil
}
