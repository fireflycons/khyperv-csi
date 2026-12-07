package rest

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/fireflycons/hypervcsi/internal/common"
)

type RestTestSuite struct {
	common.SuiteBase
}

func TestRestPackage(t *testing.T) {
	suite.Run(t, new(RestTestSuite))
}
