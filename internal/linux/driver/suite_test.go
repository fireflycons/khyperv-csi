//go:build linux

package driver

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/fireflycons/hypervcsi/internal/common"
)

type driverTestSuite struct {
	common.SuiteBase
}

func TestDriverPackage(t *testing.T) {
	suite.Run(t, new(driverTestSuite))
}
