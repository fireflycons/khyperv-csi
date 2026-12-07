package filecopy

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/fireflycons/hypervcsi/internal/common"
)

type FileCopyTestSuite struct {
	common.SuiteBase
}

func TestFileCopyPackage(t *testing.T) {
	suite.Run(t, new(FileCopyTestSuite))
}
