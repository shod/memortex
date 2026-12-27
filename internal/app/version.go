package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/apiproto"
)

// runVersion implements the version command: it prints the version line to
// stdout and needs no configuration.
//
// @created-by T015
// @modified-by T016
// @spec FR-001
func runVersion(_ context.Context, env cmdEnv, _ []string) int {
	_, _ = fmt.Fprintln(env.Stdout, version.String())
	_, _ = fmt.Fprintln(env.Stdout, editionLine(env.ModuleNames))
	return ExitOK
}

// editionOf maps the names of all built-in modules (enabled or not) to the
// edition: no module is the community edition, any module is the enterprise one.
//
// @created-by T002
func editionOf(modules []string) string {
	if len(modules) == 0 {
		return apiproto.EditionCommunity
	}
	return apiproto.EditionEnterprise
}

// editionLine returns the second line of the version output: the community
// edition has no module; an enterprise build lists its modules.
//
// @created-by T016
// @modified-by T002
func editionLine(modules []string) string {
	if editionOf(modules) == apiproto.EditionCommunity {
		return "edition: " + apiproto.EditionCommunity
	}
	return "edition: enterprise (" + strings.Join(modules, ", ") + ")"
}
