package rest

type ExpandVolumeResponse struct {
	CapacityBytes         int64
	NodeExpansionRequired bool
}
