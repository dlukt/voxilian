#include "ClientSession.h"

#include "World/WorldV1.h"

namespace Voxilian::Client
{
namespace
{
constexpr int32 CellMM = WorldV1::CellSize * 1000;

FIntPoint CellOfChunk(FIntPoint Key)
{
    return {Key.X >> 1, Key.Y >> 1};
}
}

bool FClientSession::Introduce(const Wire::FCellSnapshot& Row)
{
    // Reject impossible addresses before scaling a cell to its four
    // chunk keys. Even an empty introduction must be reachable on v1.
    constexpr int32 Bound = MAX_int32 / CellMM + 1 + WorldV1::Reach;
    if (Row.Cell.X < -Bound || Row.Cell.X > Bound || Row.Cell.Y < -Bound || Row.Cell.Y > Bound) { return false; }

    TSet<uint32> Seen;
    for (const auto& Entry : Row.Entities)
    {
        if (!WorldV1::ContainsMM(Row.Cell, Entry.Pos) || Seen.Contains(Entry.Entity)) { return false; }
        Seen.Add(Entry.Entity);
        if (auto* Existing = State.Entities.Find(Entry.Entity))
        {
            if (Existing->Kind != Entry.Kind || Existing->Proto != Entry.Proto) { return false; }
            *Existing = Entry;
        }
        else if (!Create(Entry)) { return false; }
    }
    if (Seen.Contains(FWorldState::Self)) { return Track(Row.Cell); }
    if (!State.Cells.Contains(Row.Cell) && !Incoming.Contains(Row.Cell))
    {
        if (Incoming.Num() == WorldV1::MaxCells)
        {
            for (uint32 Index = 0; Index < 4; ++Index) { PendingChunks.Remove(ChunkKey(Incoming[0], Index)); }
            Incoming.RemoveAt(0);
        }
        Incoming.Add(Row.Cell);
    }
    return true;
}

bool FClientSession::ReceiveChunk(const Wire::FChunkFragment& Fragment)
{
    if (Welcome.Mode != 0 || Fragment.Chunk >= 4 || Fragment.Fragment || Fragment.Count != 1) { return false; }
    const bool bActive = State.Cells.Contains(Fragment.Cell);
    if (!bActive && !Incoming.Contains(Fragment.Cell)) { return true; } // departed before delivery
    const FIntPoint Key = ChunkKey(Fragment.Cell, Fragment.Chunk);
    auto Materials = WorldV1::DecodeChunk(Fragment.Bytes);
    if (Materials.IsEmpty()) { return false; }
    auto& Chunks = bActive ? State.Chunks : PendingChunks;
    if (const auto* Present = Chunks.Find(Key)) { return *Present == Materials; }
    Chunks.Add(Key, MoveTemp(Materials));
    if (bActive) { ++State.TerrainRevision; }
    return true;
}

FIntPoint FClientSession::MovementCell(FIntVector Pos) const
{
    // Positions round to signed millimetres after subscription. At the
    // exact seam keep the previous side unless a new outer row tells us
    // which of the two possible centres the gateway actually entered.
    auto Axis = [&](int32 Value, int32 I)
    {
        const int32 High = FMath::FloorToInt32(double(Value) / CellMM);
        if (Value % CellMM) { return High; }
        int32 Chosen = (*OwnerCell)[I] == High - 1 ? High - 1 : High;
        for (FIntPoint New : Incoming)
        {
            if (New[I] == High - 1 - WorldV1::Reach) { Chosen = High - 1; }
            if (New[I] == High + WorldV1::Reach) { Chosen = High; }
        }
        return Chosen;
    };
    return {Axis(Pos.X, 0), Axis(Pos.Z, 1)};
}

bool FClientSession::Track(FIntPoint Cell)
{
    if (Cell == *OwnerCell) { return true; }
    OwnerCell = Cell;
    State.Cells = WorldV1::Coverage(Cell);
    for (auto It = State.Chunks.CreateIterator(); It; ++It)
    {
        if (!State.Cells.Contains(CellOfChunk(It.Key()))) { It.RemoveCurrent(); }
    }
    for (auto& Pair : PendingChunks)
    {
        if (State.Cells.Contains(CellOfChunk(Pair.Key))) { State.Chunks.Add(Pair.Key, MoveTemp(Pair.Value)); }
    }
    Incoming.Reset();
    PendingChunks.Reset();
    ++State.TerrainRevision;
    return Welcome.Mode == 0 || FillTerrain();
}

bool FClientSession::ShowShop(const Wire::FShopList& Shop)
{
    const auto* Vendor = State.Entities.Find(Shop.Vendor);
    if (!Vendor || Vendor->Kind != 3 || Shop.Listings.IsEmpty() || State.Shops.Contains(Shop.Vendor)) { return false; }
    State.Shops.Add(Shop.Vendor, Shop.Listings);
    return true;
}
}
