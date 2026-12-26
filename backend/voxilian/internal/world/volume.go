package world

// VolumeFlags combines all volumes covering a world position. Constants
// are shared between the simulation and both world sources (§9.7.1).
type VolumeFlags uint32

// VolumeNone is the zero volume-flag value: no volume annotations at
// the sampled position.
const VolumeNone VolumeFlags = 0

const (
	SafeDeath VolumeFlags = 1 << iota
	NoPK
	NoCombat
	Sanctuary
	TripleHeal
	Hometown
	KillZone
	NoMagic
	NoMobCombat
	Underworld
	Interior
	Arena
	NewbieArea
)
