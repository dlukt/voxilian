package world

import "errors"

var ErrInvalidWorld = errors.New("world: invalid world data")

const (
	ModeClassic uint8 = iota
	ModeProcedural
)
const (
	Version        uint32 = 1
	FloorY                = -1
	ChunkEncoding  byte   = 1
	VoxelsPerChunk        = ChunkEdgeVoxels * ChunkEdgeVoxels * ChunkEdgeVoxels
	ChunksPerCell         = (CellSizeMeters / ChunkEdgeVoxels) * (CellSizeMeters / ChunkEdgeVoxels)
)

// Material IDs are stable voxel-stream values. A walkable floor
// occupies Y=-1. Actors stand in the air immediately above it.
type Material uint8

const (
	MatAir Material = iota
	MatGrass
	MatSand
	MatSoil
	MatStone
	MatSlate
	MatBrick
	MatCobble
	MatWater
	MatPlanks
	MatTimber
	MatLeaves
	MatReed
	MatCanvas
	MatTerracotta
	MatCopper
	MatGlass
	MatSnow
	MatIce
	MatBasalt
	MatAsh
	MatEmber
	MatObsidian
	MatCrystal
	MatPortal
	MatLimestone
	MatMoss
	MatIron
	MatCloth
	MatClay
	MatGravel
	MatShingle
	materialCount
)

type Chunk [VoxelsPerChunk]Material

// Info maps directly to the world descriptor in the welcome frame.
type Info struct {
	Mode    uint8
	Seed    uint64
	Version uint32
}

type Node struct {
	ID        uint16
	Position  Vec3
	Alignment int
}

type Landmarks struct {
	Home, Underworld Vec3
	Sites            []TravelSite
	Nodes            []Node
}

// Encounter is the geometry protected from procedural generation.
// Multiple creatures may share the same footprint.
type Encounter struct {
	Center Vec3
	Radius int
}

// WorldSource can be shared by the owner and all streaming sessions.
// Implementations are immutable. Query results belong to the caller.
type WorldSource interface {
	ValidateRelease() error
	ValidateEncounters([]Encounter) error
	Info() Info
	Landmarks() Landmarks
	SolidAt(Vec3) bool
	VolumeFlagsAt(Vec3) VolumeFlags
	PortalAt(Vec3) (Vec3, bool)
	IslandAt(Vec3) bool
	InteriorAt(CellCoord) uint16
	Chunk(CellCoord, uint32) (Chunk, bool)
}

// Box includes the minimum corner and excludes each maximum plane.
type Box struct{ Min, Max Vec3 }

func (b Box) Contains(p Vec3) bool {
	return b.Min.X <= p.X && p.X < b.Max.X && b.Min.Y <= p.Y && p.Y < b.Max.Y && b.Min.Z <= p.Z && p.Z < b.Max.Z
}
func (b Box) includes(c Box) bool {
	return b.Contains(c.Min) && c.Max.X <= b.Max.X && c.Max.Y <= b.Max.Y && c.Max.Z <= b.Max.Z
}
func (b Box) intersects(c Box) bool {
	return b.Min.X < c.Max.X && c.Min.X < b.Max.X && b.Min.Y < c.Max.Y && c.Min.Y < b.Max.Y && b.Min.Z < c.Max.Z && c.Min.Z < b.Max.Z
}

type Portal struct {
	Name        string
	Box         Box
	Destination Vec3
}
