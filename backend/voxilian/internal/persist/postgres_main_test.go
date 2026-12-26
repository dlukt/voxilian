package persist

import (
	"testing"

	"github.com/dlukt/voxilian/internal/simtest"
)

func TestMain(m *testing.M) { simtest.RunWithPostgres(m) }
