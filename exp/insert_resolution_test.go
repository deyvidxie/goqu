package exp_test

import (
	"testing"

	"github.com/doug-martin/goqu/v9/exp"
	"github.com/stretchr/testify/assert"
)

func TestInsertResolution(t *testing.T) {
	for r, name := range map[exp.InsertResolution]string{
		exp.IgnoreResolution:  "IGNORE",
		exp.ReplaceResolution: "REPLACE",
		0:                     "0",
		7:                     "7",
	} {
		assert.Equal(t, name, r.String())
		assert.Equal(t, name != "0" && name != "7", r.IsValid(), name)
	}
}
