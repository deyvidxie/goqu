package exp_test

import (
	"testing"

	"github.com/doug-martin/goqu/v9/exp"
	"github.com/stretchr/testify/assert"
)

func TestInsertResolution(t *testing.T) {
	for r, want := range map[exp.InsertResolution]struct {
		name  string
		valid bool
	}{
		exp.IgnoreResolution:  {"IGNORE", true},
		exp.ReplaceResolution: {"REPLACE", true},
		0:                     {"0", false},
		7:                     {"7", false},
	} {
		assert.Equal(t, want.name, r.String())
		assert.Equal(t, want.valid, r.IsValid(), want.name)
	}
}
