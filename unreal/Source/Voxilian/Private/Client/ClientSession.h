#pragma once

#include "CoreMinimal.h"
#include "Protocol/VoxilianProtocol.h"

namespace Voxilian::Client
{
FIntPoint ChunkKey(FIntPoint Cell, uint32 Index);

enum class EPhase : uint8 { Connected, Authenticated, Entering, Staging, Playing, Closed };

struct FMarketPack
{
    int64 Coins = 0, Arrows = 0;
    bool bMace = false;
};

struct FArrowOffer
{
    static constexpr uint16 Listing = 2201;
    uint32 Vendor = 0, Price = 0;
    uint16 Quantity = 0;
    // From the last server-confirmed feet to the vendor, in UE axes, metres.
    FVector Offset = FVector::ZeroVector;

    bool InReach() const { return Vendor && Offset.SizeSquared() <= 9.; }
    bool Facing(FRotator View) const;
    bool Matches(const FArrowOffer& Seen) const
    {
        return Vendor && Vendor == Seen.Vendor && Price == Seen.Price && Quantity == Seen.Quantity;
    }
};

struct FChatLine
{
    uint32 Sequence;
    uint8 Channel;
    FString Speaker, Text;
};

// The session owns this data. No actor, input handler or UI is allowed to
// see the staging copy before the server publishes the world with 219.
struct FWorldState
{
    static constexpr uint32 Self = 1;
    FString Name;
    uint16 Level = 0;
    TArray<FIntPoint> Cells;
    TMap<FIntPoint, TArray<uint8>> Chunks;
    // A confirmed classic landing can precede its terrain. This small
    // authored preview never contributes to readiness or received counts.
    TMap<FIntPoint, TArray<uint8>> Landing;
    TSet<FIntPoint> ChangedLandings;
    void InstallChunk(FIntPoint Key, TArray<uint8> Materials);
    const TArray<uint8>* Surface(FIntPoint Key) const;
    TMap<uint32, Wire::FEntity> Entities;
    TMap<uint32, TArray<Wire::FShopListing>> Shops;
    TMap<uint32, Wire::FInventoryEntry> Inventory;
    TMap<uint32, TMap<uint8, Wire::FStatEntry>> Stats;
    TMap<uint16, Wire::FStatEntry> Spells, Skills;
    // The wire carries no remote player names. Number arrivals locally,
    // like Godot, and retire the association with the handle.
    TMap<uint32, uint32> Travelers;
    uint32 NextTraveler = 0;
    TArray<FChatLine> Chat;
    // Introductions and retirements can straddle the owner's change of
    // district. Keep protocol handles until 206 but only show this view.
    bool InView(uint32 Handle) const;
    FMarketPack Pack() const;
    FArrowOffer Fletcher() const;
    FString Speaker(uint32 Handle) const;
    uint32 Coat(uint32 Handle) const;
    uint32 LastInput = 0;
    uint32 TerrainRevision = 0;

    // -1 outside the visible terrain. Positions here are game metres.
    int32 MaterialAt(FVector Point) const;
};

class FClientSession
{
public:
    // A replay starts at Welcome. A live socket starts at sequence 1 in
    // both directions, including the client's Hello.
    void OpenLive();
    bool Accept(TConstArrayView<uint8> Frame, Wire::EDirection Direction, Wire::FMessage* Received = nullptr);
    void Close();

    bool ExpireAmbiguousRenewal();
    bool AwaitingRenewal() const { return Renewal != ERenewal::None; }
    EPhase Phase() const { return Current; }
    const FWorldState* Visible() const { return Current == EPhase::Playing ? &State : nullptr; }
    int32 StagedCells() const { return Current == EPhase::Staging ? State.Cells.Num() : 0; }
    int32 StagedChunks() const { return Current == EPhase::Staging ? State.Chunks.Num() : 0; }
    TConstArrayView<Wire::FCharacterSummary> Roster() const { return Characters; }
    uint32 NextClientSeq() const { return ClientSeq.Get(0) + 1u; }
    uint32 LastServerSeq() const { return ServerSeq.Get(0); }
    uint32 ServerTick() const { return Tick; }

private:
    // A v1 error has no request ID. The gateway handles account
    // requests serially, through 219 for an accepted character.
    enum class ERenewal : uint8 { None, AfterCharacter, Next, Ambiguous };
    ERenewal Renewal = ERenewal::None;
    void CompleteCharacterRequest();
    bool Dispatch(const Wire::FMessage& Message);
    void ClearWorld();
    bool Stage(const Wire::FMessage& Message);
    bool Create(const Wire::FEntity& Entity);

    bool Update(const Wire::FMessage& Message);
    bool Introduce(const Wire::FCellSnapshot& Row);
    bool ReceiveChunk(const Wire::FChunkFragment& Fragment);
    bool Track(FIntPoint Cell, FIntVector PreviousMM);
    void PreviewLanding(FVector Position);
    bool FillTerrain();
    FIntPoint MovementCell(FIntVector Pos) const;
    bool ShowShop(const Wire::FShopList& Shop);
    bool ApplyStats(uint32 Entity, TConstArrayView<Wire::FStatEntry> Rows, bool bGroup);
    bool Learn(TConstArrayView<Wire::FStatEntry> Rows);

    TSet<uint32> Retired;
    TMap<uint16, Wire::FStatEntry> NextSpells, NextSkills;
    int32 Remaining = -1;
    uint32 LastAbility = 0;
    TOptional<uint32> ClientSeq, ServerSeq;
    Wire::FWelcome Welcome{};
    TArray<Wire::FCharacterSummary> Characters;
    TOptional<FIntPoint> OwnerCell;
    // At most one field of view of announced cells awaiting an owner 205.
    TArray<FIntPoint> Incoming;
    TMap<FIntPoint, TArray<uint8>> PendingChunks;
    uint8 Operation = 0;
    bool bSealed = false, bLeaving = false, bAwaitingList = false;
    EPhase Current = EPhase::Connected;
    uint32 Tick = 0;
    FWorldState State;
};
}
