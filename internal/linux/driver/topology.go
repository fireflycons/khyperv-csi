//go:build linux

package driver

import (
	"github.com/container-storage-interface/spec/lib/go/csi"
)

// topology returns the topology segment of this driver's Hyper-V host.
// Every volume, and every node, is in the segment of its host.
func (d *Driver) topology() *csi.Topology {
	return &csi.Topology{
		Segments: map[string]string{
			TopologyKeyHost: d.hostName,
		},
	}
}

// isOnThisHost reports whether the topology is this driver's Hyper-V host.
func (d *Driver) isOnThisHost(t *csi.Topology) bool {
	return t.GetSegments()[TopologyKeyHost] == d.hostName
}

// canSatisfy reports whether a volume created on this host meets the
// requirements. Only the requisite topologies constrain where a volume
// can be. The preferred ones only order the choice.
func (d *Driver) canSatisfy(req *csi.TopologyRequirement) bool {

	requisite := req.GetRequisite()

	if len(requisite) == 0 {
		return true
	}

	for _, t := range requisite {
		if d.isOnThisHost(t) {
			return true
		}
	}

	return false
}
