package protocol

import (
	"fmt"
	"github.com/ServerDeveloper9447/hushring/internal/config"
	"strings"
)

const (
	Scheme         = "hush"
	EnvPlaceholder = "@env"
)

type Target struct {
	Project string
	Env     string
	Key     string
}

func ParseArg(rawURI string) (Target, error) {
	if !strings.HasPrefix(rawURI, Scheme+"://") {
		return Target{}, fmt.Errorf("invalid URI scheme: %q", rawURI)
	}
	rest := strings.TrimPrefix(rawURI, Scheme+"://")
	if idx := strings.IndexAny(rest, "?#"); idx != -1 {
		rest = rest[:idx]
	}
	rest = strings.Trim(rest, "/")
	if rest == "" {
		return Target{}, fmt.Errorf("empty URI target: %q", rawURI)
	}
	parts := strings.Split(rest, "/")
	if len(parts) > 3 {
		return Target{}, fmt.Errorf("expected hush://<project>/<env>/<key>, got: %q", rawURI)
	}
	for i, p := range parts {
		if i == 1 && p == EnvPlaceholder {
			continue
		}
		if err := config.ValidateName(p); err != nil {
			return Target{}, err
		}
	}
	t := Target{Project: strings.ToLower(parts[0])}
	if len(parts) >= 2 {
		t.Env = parts[1]
	}
	if len(parts) == 3 {
		t.Key = parts[2]
	}
	return t, nil
}
