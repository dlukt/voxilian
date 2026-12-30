#include "ClientSession.h"

namespace Voxilian::Client
{
bool FClientSession::Update(const Wire::FMessage& Message)
{
    using Wire::EOp;
    const auto& P = Message.Payload;
    switch (Message.Op)
    {
    case EOp::CellSnapshot:
        return Introduce(P.Get<Wire::FCellSnapshot>());
    case EOp::ChunkFragment:
        return ReceiveChunk(P.Get<Wire::FChunkFragment>());
    case EOp::ShopList:
        return ShowShop(P.Get<Wire::FShopList>());
    case EOp::EntityCreate:
        return Create(P.Get<Wire::FEntity>());
    case EOp::EntityMove:
    {
        const auto& Move = P.Get<Wire::FEntityMove>();
        auto* Actor = State.Entities.Find(Move.Entity);
        if (!Actor) { return false; }
        const FIntVector Previous = Actor->Pos;
        Actor->Pos = Move.Pos;
        Actor->Speed = Move.Speed;
        Actor->Angle = Move.Angle;
        if (Move.Entity == FWorldState::Self)
        {
            State.LastInput = Move.LastInput;
            return Track(MovementCell(Move.Pos), Previous);
        }
        return true;
    }
    case EOp::EntityRemove:
    {
        const uint32 Handle = P.Get<Wire::FEntityRemove>().Entity;
        if (Handle == FWorldState::Self || !(State.Entities.Remove(Handle) || State.Inventory.Remove(Handle)))
        {
            return false;
        }
        State.Travelers.Remove(Handle);
        State.Shops.Remove(Handle);
        State.Stats.Remove(Handle);
        Retired.Add(Handle);
        return true;
    }
    case EOp::Said:
    {
        const auto& Said = P.Get<Wire::FSaid>();
        // Copy the label while the sender is visible. A later departure
        // or a new traveler must not rename old messages.
        if (State.Chat.Num() == 32) { State.Chat.RemoveAt(0); }
        State.Chat.Add({Message.Seq, Said.Channel, State.Speaker(Said.From), Said.Text});
        return true;
    }
    case EOp::Effect:
    case EOp::Death:
        // Nearby broadcasts are valid even without a combat
        // overlay. Entity removal is an independent server message.
        return true;
    case EOp::Stat:
    {
        const auto& Row = P.Get<Wire::FStat>();
        return ApplyStats(Row.Entity, {&Row.Entry, 1}, false);
    }
    case EOp::StatGroup:
    {
        const auto& Group = P.Get<Wire::FStatGroup>();
        return ApplyStats(Group.Entity, Group.Stats, true);
    }
    case EOp::InventoryDelta:
    {
        TSet<uint32> Seen;
        for (const auto& Value : P.Get<Wire::FInventoryDelta>().Items)
        {
            const auto* Previous = State.Inventory.Find(Value.Item);
            if (!Value.Item || !Value.Proto || !Value.Qty || Value.Location > 3 || Seen.Contains(Value.Item)
                || State.Entities.Contains(Value.Item) || Retired.Contains(Value.Item)
                || (Previous && Previous->Proto != Value.Proto)) { return false; }
            Seen.Add(Value.Item);
            State.Inventory.Add(Value.Item, Value);
        }
        return true;
    }
    default:
        return false;
    }
}

bool FClientSession::ApplyStats(uint32 Entity, TConstArrayView<Wire::FStatEntry> Rows, bool bGroup)
{
    if (!State.Entities.Contains(Entity) || Rows.IsEmpty()) { return false; }
    for (const auto& Row : Rows)
    {
        if (Row.StatId >= 8 && Row.StatId <= 11) { return bGroup && Entity == FWorldState::Self && Learn(Rows); }
    }
    auto& ById = State.Stats.FindOrAdd(Entity);
    for (const auto& Row : Rows) { ById.Add(Row.StatId, Row); }
    return true;
}

bool FClientSession::Learn(TConstArrayView<Wire::FStatEntry> Rows)
{
    // One count followed by (spell or skill, proficiency) pairs. A partial
    // replacement must never overwrite the last complete private list.
    if (Rows[0].StatId == 8)
    {
        if (Remaining != -1 || Rows[0].Value < 0 || Rows[0].Value > 2 * MAX_uint16) { return false; }
        Remaining = Rows[0].Value;
        LastAbility = 0;
        Rows = Rows.RightChop(1);
    }
    if (Rows.Num() % 2 || Rows.Num() > 2 * FMath::Min(511, Remaining)
        || (Rows.IsEmpty() && Remaining > 0)) { return false; }
    for (int32 I = 0; I < Rows.Num(); I += 2)
    {
        const auto& Id = Rows[I];
        const auto& Rank = Rows[I + 1];
        if ((Id.StatId != 9 && Id.StatId != 10) || Id.Value < 1 || Id.Value > MAX_uint16
            || Rank.StatId != 11 || Rank.Min != 1 || Rank.Max != 99 || Rank.Value < 1 || Rank.Value > 99
            || (Rank.CurMax != 0 && Rank.CurMax != 99)) { return false; }
        const uint32 Key = (uint32(Id.StatId) << 16) | uint32(Id.Value);
        if (Key <= LastAbility) { return false; }
        LastAbility = Key;
        (Id.StatId == 9 ? NextSpells : NextSkills).Add(uint16(Id.Value), Rank);
        --Remaining;
    }
    if (!Remaining)
    {
        State.Spells = MoveTemp(NextSpells);
        State.Skills = MoveTemp(NextSkills);
        Remaining = -1;
    }
    return true;
}
}
