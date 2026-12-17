package server

import (
	"errors"
	"regexp"
	"strings"
)

// goalDomainRE also lets ask_operator.go recognize bare host names in goal text.
var goalDomainRE = regexp.MustCompile(`(?i)\b[a-z0-9][a-z0-9-]{1,61}\.[a-z]{2,}(:[0-9]+)?(/\S*)?\b`)

// goalGateCheck only requires a non-empty goal. Target inventory belongs to the
// description, linked companies/tasks, and scope; requiring a domain or minimum
// length in the goal text rejected valid objectives and task templates.
func goalGateCheck(goal string) error {
	if strings.TrimSpace(goal) == "" {
		return errors.New("goal is required")
	}
	return nil
}
