package rest

import (
	"net/url"
)

const (
	testSnapshotID = "a3bb189e-8bf9-4888-9912-ace4e6543002"
	testVolumeID   = "0F8FAD5B-D9CB-469F-A165-70867728950E"
)

func (s *RestTestSuite) TestCreateVolumeQueryRoundTrip() {

	for _, tc := range []struct {
		name    string
		options VolumeOptions
		source  VolumeSource
	}{
		{name: "nothing"},
		{name: "options", options: VolumeOptions{BlockSize: 1 << 20}},
		{name: "snapshot", source: VolumeSource{SnapshotID: testSnapshotID}},
		{name: "volume", source: VolumeSource{VolumeID: testVolumeID}},
	} {
		s.Run(tc.name, func() {
			options, source, err := ParseCreateVolumeQuery(CreateVolumeQuery(tc.options, tc.source))

			s.Require().NoError(err)
			s.Require().Equal(tc.options, options)
			s.Require().Equal(tc.source, source)
		})
	}
}

func (s *RestTestSuite) TestParseCreateVolumeQueryRejects() {

	for _, tc := range []struct {
		name  string
		query url.Values
	}{
		{"both sources", url.Values{SourceSnapshotID: {testSnapshotID}, SourceVolumeID: {testVolumeID}}},
		{"source with options", url.Values{SourceSnapshotID: {testSnapshotID}, OptionBlockSize: {"1048576"}}},
		{"source not a UUID", url.Values{SourceVolumeID: {"pvc-1"}}},
		{"source given twice", url.Values{SourceSnapshotID: {testSnapshotID, testSnapshotID}}},
		{"unknown parameter", url.Values{"sourceThing": {testSnapshotID}}},
	} {
		s.Run(tc.name, func() {
			_, _, err := ParseCreateVolumeQuery(tc.query)
			s.Require().Error(err)
		})
	}
}
