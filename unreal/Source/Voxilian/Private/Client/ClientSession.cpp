#include "ClientSession.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
// Only use cells in the validated view around a signed millimetre position.
FIntPoint ChunkKey(FIntPoint Cell, uint32 Index)
{
    return FIntPoint(Cell.X * 2 + int32(Index & 1), Cell.Y * 2 + int32(Index >> 1));
}

void FClientSession::OpenLive()
{
    *this = FClientSession();
    ClientSeq = ServerSeq = 0u;
}

bool FClientSession::Accept(TConstArrayView<uint8> Frame, Wire::EDirection Direction, Wire::FMessage* Received)
{
    auto Message = Wire::DecodeFrame(Frame, Direction);
    const bool bInbound = Direction == Wire::EDirection::ServerToClient;
    TOptional<uint32>& Previous = bInbound ? ServerSeq : ClientSeq;
    if (!Message || (Previous && Message->Seq != *Previous + 1u) || !Dispatch(*Message))
    {
        Close();
        return false;
    }
    Previous = Message->Seq;
    if (bInbound) { Tick = Message->Tick; }
    if (Received) { *Received = MoveTemp(*Message); }
    return true;
}

void FClientSession::Close()
{
    *this = FClientSession();
    Current = EPhase::Closed;
}

const TArray<uint8>* FWorldState::Surface(FIntPoint Key) const
{
    if (const auto* Chunk = Chunks.Find(Key)) { return Chunk; }
    return Landing.Find(Key);
}

int32 FWorldState::MaterialAt(FVector Point) const
{
    const auto Address = WorldV1::Locate(Point);
    if (!Address || !Cells.Contains(Address->Cell)) { return -1; }
    const auto* Chunk = Surface(ChunkKey(Address->Cell, Address->Index));
    return Chunk ? (*Chunk)[Address->Offset] : -1;
}

void FClientSession::ClearWorld()
{
    State = FWorldState();
    OwnerCell.Reset();
    Incoming.Reset();
    PendingChunks.Reset();
    Retired.Reset();
    NextSpells.Reset();
    NextSkills.Reset();
    Remaining = -1;
    LastAbility = 0;
    bSealed = bLeaving = false;
    Current = EPhase::Authenticated;
}

void FClientSession::CompleteCharacterRequest()
{
    if (Renewal == ERenewal::AfterCharacter) { Renewal = ERenewal::Next; }
}

bool FClientSession::ExpireAmbiguousRenewal()
{
    if (Renewal != ERenewal::Ambiguous) { return false; }
    Renewal = ERenewal::None;
    return true;
}

bool FClientSession::Dispatch(const Wire::FMessage& Message)
{
    using Wire::EOp;
    const auto& P = Message.Payload;
    if (Current == EPhase::Closed) { return false; }
    if (Message.Op == EOp::Error)
    {
        const uint16 Code = P.Get<Wire::FError>().Code;
        if (Current == EPhase::Playing)
        {
            // A prior gameplay rejection may be in flight when we send
            // 101. Neither invalid handle nor action denied can answer it.
            if (Code == 12 || Code == 13) { return true; }
            // Both gameplay and auth can return retry/rate limited. Keep
            // accepting 201 until the usual timeout without extending the
            // confirmed expiry. A missing 201 then triggers a fresh token.
            if ((Renewal == ERenewal::Next || Renewal == ERenewal::Ambiguous) && (Code == 6 || Code == 11))
            {
                Renewal = ERenewal::Ambiguous;
                return true;
            }
        }
        if (Renewal == ERenewal::Next || Renewal == ERenewal::Ambiguous)
        {
            Renewal = ERenewal::None;
            return true;
        }
        CompleteCharacterRequest();
        if (Current == EPhase::Entering || Current == EPhase::Staging) { ClearWorld(); }
        Operation = 0;
        bAwaitingList = bLeaving = false;
        return true;
    }
    if (Current == EPhase::Connected)
    {
        if (Message.Op == EOp::Hello) { return ClientSeq && *ClientSeq == 0; }
        if (Message.Op != EOp::Welcome || (ClientSeq && *ClientSeq != 1)) { return false; }
        Welcome = P.Get<Wire::FWelcome>();
        Current = EPhase::Authenticated;
        return true;
    }
    if (Message.Op == EOp::Reauth)
    {
        if (AwaitingRenewal()) { return false; }
        Renewal = (bAwaitingList || bLeaving || Operation || Current == EPhase::Staging)
            ? ERenewal::AfterCharacter : ERenewal::Next;
        return true;
    }
    if (Message.Op == EOp::ReauthOK)
    {
        if (!AwaitingRenewal()) { return false; }
        Renewal = ERenewal::None;
        return true;
    }
    if (Message.Op == EOp::CharacterList)
    {
        if ((Current != EPhase::Authenticated && !bLeaving) || Operation || bAwaitingList) { return false; }
        bAwaitingList = true;
        return true;
    }
    if (Message.Op == EOp::CharacterListResult)
    {
        if (!bAwaitingList) { return false; }
        bAwaitingList = false;
        CompleteCharacterRequest();
        Characters = P.Get<Wire::FCharacterListResult>().Characters;
        if (bLeaving) { ClearWorld(); }
        return Characters.Num() <= 2 && !Characters.ContainsByPredicate([](const auto& Row) { return Row.Slot > 1; })
            && (Characters.Num() < 2 || Characters[0].Slot != Characters[1].Slot);
    }
    if (Message.Op == EOp::CharacterOp)
    {
        const auto& Result = P.Get<Wire::FCharacterOp>();
        if (!Operation || Result.Operation != Operation || Result.Ok > 1) { return false; }
        Operation = 0;
        if (Result.Operation == 3 && Result.Ok) { Current = EPhase::Staging; }
        else { CompleteCharacterRequest(); ClearWorld(); }
        return true;
    }
    switch (Current)
    {
    case EPhase::Authenticated:
        if (Operation || bAwaitingList) { return false; }
        if (Message.Op == EOp::CharacterCreate)
        {
            Operation = 1;
            return P.Get<Wire::FCharacterCreate>().Slot <= 1;
        }
        if (Message.Op == EOp::EnterWorld)
        {
            const uint8 Slot = P.Get<Wire::FSlot>().Slot;
            const auto* Selected = Characters.FindByPredicate([Slot](const auto& Row) { return Row.Slot == Slot; });
            if (!Selected) { return false; }
            State.Name = Selected->Name;
            State.Level = Selected->Level;
            Operation = 3;
            Current = EPhase::Entering;
            return true;
        }
        return false;
    case EPhase::Staging:
        return Stage(Message);
    case EPhase::Playing:
        if (Message.Op == EOp::LeaveWorld && !bLeaving) { bLeaving = true; return true; }
        if (Message.Op == EOp::Ack || Message.Op == EOp::Move ||
            Message.Op == EOp::Buy || Message.Op == EOp::Say) { return !bLeaving; }
        return Update(Message);
    default:
        return false;
    }
}

bool FClientSession::Create(const Wire::FEntity& Entity)
{
    if (!Entity.Entity || !Entity.Kind || State.Entities.Contains(Entity.Entity)
        || State.Inventory.Contains(Entity.Entity) || Retired.Contains(Entity.Entity)) { return false; }
    State.Entities.Add(Entity.Entity, Entity);
    if (Entity.Kind == 1 && Entity.Entity != FWorldState::Self)
    {
        State.Travelers.Add(Entity.Entity, State.NextTraveler++);
    }
    return true;
}

bool FClientSession::FillTerrain()
{
    for (FIntPoint Cell : State.Cells)
    {
        for (uint32 Index = 0; Index < 4; ++Index)
        {
            const FIntPoint Key = ChunkKey(Cell, Index);
            if (State.Chunks.Contains(Key)) { continue; }
            auto Materials = WorldV1::GenerateChunk(Cell, Index, Welcome.Seed);
            if (Materials.IsEmpty()) { return false; }
            State.Chunks.Add(Key, MoveTemp(Materials));
        }
    }
    return true;
}

bool FClientSession::Stage(const Wire::FMessage& Message)
{
    using Wire::EOp;
    const auto& P = Message.Payload;
    if (Message.Op == EOp::CellSnapshot)
    {
        if (bSealed || State.Cells.Num() >= WorldV1::MaxCells) { return false; }
        const auto& Row = P.Get<Wire::FCellSnapshot>();
        if (State.Cells.Num())
        {
            const auto& Last = State.Cells.Last();
            if (Row.Cell.X < Last.X || (Row.Cell.X == Last.X && Row.Cell.Y <= Last.Y)) { return false; }
        }
        State.Cells.Add(Row.Cell);
        for (const auto& Entity : Row.Entities)
        {
            if (!WorldV1::ContainsMM(Row.Cell, Entity.Pos) || !Create(Entity)) { return false; }
            if (Entity.Entity == FWorldState::Self)
            {
                if (Entity.Kind != 1) { return false; }
                OwnerCell = Row.Cell;
            }
        }
        return true;
    }
    if (!bSealed)
    {
        if (!OwnerCell || State.Cells != WorldV1::Coverage(*OwnerCell)) { return false; }
        bSealed = true;
    }

    const int32 Count = State.Chunks.Num();
    if (Message.Op == EOp::ShopList)
    {
        return !Count && ShowShop(P.Get<Wire::FShopList>());
    }
    if (Message.Op == EOp::ChunkFragment)
    {
        const auto& Fragment = P.Get<Wire::FChunkFragment>();
        if (Welcome.Mode != 0 || !State.Cells.IsValidIndex(Count / 4) || State.Cells[Count / 4] != Fragment.Cell
            || Fragment.Chunk != uint32(Count % 4) || Fragment.Fragment || Fragment.Count != 1) { return false; }
        auto Materials = WorldV1::DecodeChunk(Fragment.Bytes);
        if (Materials.IsEmpty()) { return false; }
        State.Chunks.Add(ChunkKey(Fragment.Cell, Fragment.Chunk), MoveTemp(Materials));
        return true;
    }
    if (Message.Op != EOp::WorldReady) { return false; }
    if (Welcome.Mode == 1 && !FillTerrain()) { return false; }
    if (State.Chunks.Num() != State.Cells.Num() * 4) { return false; }
    CompleteCharacterRequest();
    Current = EPhase::Playing;
    return true;
}
}
