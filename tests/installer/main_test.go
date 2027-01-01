package installer_test

import (
	"testing"

	"github.com/yhagus/kratos-craft/tests/support"
)

func TestMain(m *testing.M) {
	defer support.CleanBinaries()
	m.Run()
}
