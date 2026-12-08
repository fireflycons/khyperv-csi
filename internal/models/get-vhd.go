package models

// VhdTypeFixed is the value of Get-VHD's VhdType for a fixed disk.
// ConvertTo-Json writes the enum as a number.
const VhdTypeFixed = 2

type GetVHDResponse struct {
	// Path to the disk file
	Path string `json:"Path"`

	// Name of the disk
	Name string `json:"Name"`

	// Size in bytes of the disk
	Size int64 `json:"Size"`

	// Size in bytes of the disk file, which is less than Size for a dynamic disk
	FileSize int64 `json:"FileSize,omitempty"`

	// UUID identifier of the disk
	DiskIdentifier string `json:"DiskIdentifier"`

	// Type of the disk, as Get-VHD's VhdType: VhdTypeFixed, or 3 for dynamic
	VhdType int `json:"VhdType,omitempty"`

	// Block size of a dynamic disk, in bytes
	BlockSize int64 `json:"BlockSize,omitempty"`

	// Logical sector size, in bytes
	LogicalSectorSize int64 `json:"LogicalSectorSize,omitempty"`

	// Physical sector size, in bytes
	PhysicalSectorSize int64 `json:"PhysicalSectorSize,omitempty"`

	// UUID of the host to which the disk is attached, if it is attached.
	Host *string `json:"Host,omitempty"`
}

type ListVHDResponse struct {
	VHDs      []GetVHDResponse `json:"VHDs"`
	NextToken string           `json:"NextToken,omitempty"`
}
