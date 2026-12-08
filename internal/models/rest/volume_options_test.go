package rest

import (
	"net/url"

	"github.com/fireflycons/hypervcsi/internal/constants"
)

func (s *RestTestSuite) TestVolumeOptionsValidate() {

	tests := []struct {
		name    string
		options VolumeOptions
		valid   bool
	}{
		{name: "none set", options: VolumeOptions{}, valid: true},
		{name: "smallest block size", options: VolumeOptions{BlockSize: constants.MiB}, valid: true},
		{name: "largest block size", options: VolumeOptions{BlockSize: 256 * constants.MiB}, valid: true},
		{name: "block size below range", options: VolumeOptions{BlockSize: 512 * constants.KiB}, valid: false},
		{name: "block size above range", options: VolumeOptions{BlockSize: 512 * constants.MiB}, valid: false},
		{name: "block size not a power of two", options: VolumeOptions{BlockSize: 3 * constants.MiB}, valid: false},
		{name: "4K sectors", options: VolumeOptions{LogicalSectorSize: 4096, PhysicalSectorSize: 4096}, valid: true},
		{name: "512e", options: VolumeOptions{LogicalSectorSize: 512, PhysicalSectorSize: 4096}, valid: true},
		{name: "logical sector size 1024", options: VolumeOptions{LogicalSectorSize: 1024}, valid: false},
		{name: "physical sector size 1024", options: VolumeOptions{PhysicalSectorSize: 1024}, valid: false},
		{name: "logical larger than physical", options: VolumeOptions{LogicalSectorSize: 4096, PhysicalSectorSize: 512}, valid: false},
		{name: "fixed", options: VolumeOptions{Fixed: true, LogicalSectorSize: 4096}, valid: true},
		{name: "fixed with block size", options: VolumeOptions{Fixed: true, BlockSize: constants.MiB}, valid: false},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			err := test.options.Validate()
			if test.valid {
				s.Require().NoError(err)
			} else {
				s.Require().Error(err)
			}
		})
	}
}

func (s *RestTestSuite) TestVolumeOptionsQueryRoundTrip() {

	options := VolumeOptions{
		BlockSize:          constants.MiB,
		LogicalSectorSize:  4096,
		PhysicalSectorSize: 4096,
	}

	q := options.Query()
	s.Require().Equal("blockSize=1048576&logicalSectorSize=4096&physicalSectorSize=4096", q.Encode())

	actual, err := VolumeOptionsFromQuery(q)
	s.Require().NoError(err)
	s.Require().Equal(options, actual)
}

func (s *RestTestSuite) TestFixedVolumeOptionsQueryRoundTrip() {

	options := VolumeOptions{Fixed: true, LogicalSectorSize: 4096}

	q := options.Query()
	s.Require().Equal("logicalSectorSize=4096&vhdType=fixed", q.Encode())

	actual, err := VolumeOptionsFromQuery(q)
	s.Require().NoError(err)
	s.Require().Equal(options, actual)
}

func (s *RestTestSuite) TestVolumeOptionsFromQueryReadsDynamic() {

	actual, err := VolumeOptionsFromQuery(url.Values{OptionVhdType: {VhdTypeDynamic}})
	s.Require().NoError(err)
	s.Require().Equal(VolumeOptions{}, actual)
}

func (s *RestTestSuite) TestVolumeOptionsQueryOmitsUnsetOptions() {

	s.Require().Empty(VolumeOptions{}.Query())
	s.Require().Equal("logicalSectorSize=4096", VolumeOptions{LogicalSectorSize: 4096}.Query().Encode())
}

func (s *RestTestSuite) TestVolumeOptionsFromQueryRejectsBadInput() {

	tests := map[string]string{
		"unknown option":   "blocksize=1048576",
		"unknown vhd type": "vhdType=differencing",
		"vhd type twice":   "vhdType=fixed&vhdType=fixed",
		"fixed with block": "vhdType=fixed&blockSize=1048576",
		"not a number":     "blockSize=1Mi",
		"zero":             "blockSize=0",
		"negative":         "logicalSectorSize=-512",
		"given twice":      "logicalSectorSize=512&logicalSectorSize=4096",
		"fails validation": "logicalSectorSize=1024",
	}

	for name, query := range tests {
		s.Run(name, func() {
			q, err := url.ParseQuery(query)
			s.Require().NoError(err)

			_, err = VolumeOptionsFromQuery(q)
			s.Require().Error(err)
		})
	}
}
