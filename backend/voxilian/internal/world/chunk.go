package world

import (
	"encoding/binary"
	"errors"
	"math"
)

var ErrInvalidChunk = errors.New("world: invalid voxel chunk")

const MaxChunkBytes = 1 + 3*VoxelsPerChunk

// ChunkOrigin returns the minimum corner of a v1 chunk. Widen
// coordinates before multiplying at either end of the cell range.
func ChunkOrigin(c CellCoord, index uint32) (Vec3, bool) {
	if index >= ChunksPerCell {
		return Vec3{}, false
	}
	return Vec3{
		X: float64(c.X)*CellSizeMeters + float64(index%2)*ChunkEdgeVoxels,
		Y: FloorY,
		Z: float64(c.Z)*CellSizeMeters + float64(index/2)*ChunkEdgeVoxels,
	}, true
}

// VoxelAt resolves a point to its exact cell, local chunk and material
// offset. Floor global components before subtracting the origin to
// preserve the voxel just below a negative boundary.
func VoxelAt(p Vec3) (CellCoord, uint32, int, bool) {
	c, err := CellForPosition(p)
	if err != nil || p.Y < FloorY || p.Y >= FloorY+ChunkEdgeVoxels {
		return CellCoord{}, 0, 0, false
	}
	x := int(int64(math.Floor(p.X)) - int64(c.X)*CellSizeMeters)
	z := int(int64(math.Floor(p.Z)) - int64(c.Z)*CellSizeMeters)
	y := int(math.Floor(p.Y)) - FloorY
	const n = ChunkEdgeVoxels
	return c, uint32(x/n + 2*(z/n)), x%n + n*(z%n) + n*n*y, true
}

// EncodeChunk emits a maximal run for every sequence of equal
// materials. The outer 218 frame provides the byte length.
func EncodeChunk(chunk Chunk) ([]byte, error) {
	out := make([]byte, 1, 128)
	out[0] = ChunkEncoding
	for i := 0; i < len(chunk); {
		v := chunk[i]
		if v >= materialCount {
			return nil, ErrInvalidChunk
		}
		end := i + 1
		for end < len(chunk) && chunk[end] == v {
			end++
		}
		out = binary.LittleEndian.AppendUint16(out, uint16(end-i))
		out = append(out, byte(v))
		i = end
	}
	return out, nil
}

// DecodeChunk accepts canonical v1 byte strings only. It never uses
// the supplied run length as an allocation size.
func DecodeChunk(data []byte) (Chunk, error) {
	var out Chunk
	if len(data) < 4 || len(data) > MaxChunkBytes || data[0] != ChunkEncoding || (len(data)-1)%3 != 0 {
		return Chunk{}, ErrInvalidChunk
	}
	at := 0
	for data = data[1:]; len(data) > 0; data = data[3:] {
		count := int(binary.LittleEndian.Uint16(data))
		v := Material(data[2])
		if count == 0 || count > len(out)-at || v >= materialCount || at != 0 && v == out[at-1] {
			return Chunk{}, ErrInvalidChunk
		}
		for range count {
			out[at] = v
			at++
		}
	}
	if at != len(out) {
		return Chunk{}, ErrInvalidChunk
	}
	return out, nil
}
