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

bool FWorldState::InView(uint32 Handle) const
{
    const auto* Entity = Entities.Find(Handle);
    if (!Entity) { return false; }
    // A snapshot can introduce distant figures before their terrain.
    // Positions at a seam may round to it from either side. Surface()
    // only includes the active district, never pending fragments.
    constexpr int32 EdgeMM = WorldV1::Edge * 1000;
    const int32 X = FMath::FloorToInt32(double(Entity->Pos.X) / EdgeMM);
    const int32 Z = FMath::FloorToInt32(double(Entity->Pos.Z) / EdgeMM);
    const bool bSeamX = Entity->Pos.X % EdgeMM == 0;
    const bool bSeamZ = Entity->Pos.Z % EdgeMM == 0;
    return Surface({X, Z}) || (bSeamX && Surface({X - 1, Z}))
        || (bSeamZ && Surface({X, Z - 1})) || (bSeamX && bSeamZ && Surface({X - 1, Z - 1}));
}

bool FClientSession::Introduce(const Wire::FCellSnapshot& Row)
{
    // Reject impossible addresses before scaling a cell to its four
    // chunk keys. Even an empty introduction must be reachable on v1.
    constexpr int32 Bound = MAX_int32 / CellMM + 1 + WorldV1::Reach;
    if (Row.Cell.X < -Bound || Row.Cell.X > Bound || Row.Cell.Y < -Bound || Row.Cell.Y > Bound) { return false; }

    const FIntVector Previous = State.Entities.FindChecked(FWorldState::Self).Pos;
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
    if (Seen.Contains(FWorldState::Self)) { return Track(Row.Cell, Previous); }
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

void FWorldState::InstallChunk(FIntPoint Key, TArray<uint8> Materials)
{
    const auto* Preview = Landing.Find(Key);
    if (Preview && *Preview != Materials) { ChangedLandings.Add(Key); }
    Landing.Remove(Key);
    Chunks.Add(Key, MoveTemp(Materials));
    ++TerrainRevision;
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
    if (bActive) { State.InstallChunk(Key, MoveTemp(Materials)); }
    else { PendingChunks.Add(Key, MoveTemp(Materials)); }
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

void FClientSession::PreviewLanding(FVector Position)
{
    // Match Godot's 6 x 6 chunk window, clipped to this district. Unknown
    // terrain beyond the landing remains solid even while moving.
    State.Landing.Reset();
    const int32 X = FMath::RoundToInt32(Position.X / WorldV1::Edge);
    const int32 Z = FMath::RoundToInt32(Position.Z / WorldV1::Edge);
    for (FIntPoint Cell : State.Cells)
    {
        for (uint32 Index = 0; Index < 4; ++Index)
        {
            const FIntPoint Key = ChunkKey(Cell, Index);
            if (Key.X < X - 3 || Key.X >= X + 3 || Key.Y < Z - 3 || Key.Y >= Z + 3
                || State.Chunks.Contains(Key)) { continue; }
            State.Landing.Add(Key, WorldV1::AuthoredChunk(Cell, Index));
        }
    }
}

bool FClientSession::Track(FIntPoint Cell, FIntVector PreviousMM)
{
    if (Cell == *OwnerCell) { return true; }
    OwnerCell = Cell;
    State.Cells = WorldV1::Coverage(Cell);
    for (auto It = State.Chunks.CreateIterator(); It; ++It)
    {
        if (!State.Cells.Contains(CellOfChunk(It.Key())))
        {
            State.ChangedLandings.Remove(It.Key());
            It.RemoveCurrent();
        }
    }
    for (auto& Pair : PendingChunks)
    {
        if (State.Cells.Contains(CellOfChunk(Pair.Key))) { State.Chunks.Add(Pair.Key, MoveTemp(Pair.Value)); }
    }
    Incoming.Reset();
    PendingChunks.Reset();
    ++State.TerrainRevision;
    if (Welcome.Mode != 0) { return FillTerrain(); }

    const FVector Position = FVector(State.Entities.FindChecked(FWorldState::Self).Pos) / 1000.;
    if (WorldV1::MatchesPortal(FVector(PreviousMM) / 1000., Position))
    {
        PreviewLanding(Position);
    }
    else
    {
        for (auto It = State.Landing.CreateIterator(); It; ++It)
        {
            if (!State.Cells.Contains(CellOfChunk(It.Key())) || State.Chunks.Contains(It.Key())) { It.RemoveCurrent(); }
        }
    }
    return true;
}

bool FClientSession::ShowShop(const Wire::FShopList& Shop)
{
    const auto* Vendor = State.Entities.Find(Shop.Vendor);
    if (!Vendor || Vendor->Kind != 3 || Shop.Listings.IsEmpty() || State.Shops.Contains(Shop.Vendor)) { return false; }
    State.Shops.Add(Shop.Vendor, Shop.Listings);
    return true;
}
}
