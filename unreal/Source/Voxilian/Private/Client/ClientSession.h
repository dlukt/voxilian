#pragma once

#include "CoreMinimal.h"
#include "Protocol/VoxilianProtocol.h"

namespace Voxilian::Client
{
enum class EPhase : uint8 { Connected, Authenticated, Entering, Staging, Playing, Closed };

// The session owns this data. No actor, input handler or UI is allowed to
// see the staging copy before the server publishes the world with 219.
struct FWorldState
{
    static constexpr uint32 Self = 1;
    FString Name;
    uint16 Level = 0;
    TArray<FIntPoint> Cells;
    TMap<FIntPoint, TArray<uint8>> Chunks;
    TMap<uint32, Wire::FEntity> Entities;
    TMap<uint32, TArray<Wire::FShopListing>> Shops;
    TMap<uint32, Wire::FInventoryEntry> Inventory;
    TMap<uint32, TMap<uint8, Wire::FStatEntry>> Stats;
    TMap<uint16, Wire::FStatEntry> Spells, Skills;
    uint32 LastInput = 0;

    // -1 outside the visible terrain. Positions here are game metres.
    int32 MaterialAt(FVector Point) const;
};

class FClientSession
{
public:
    bool Accept(TConstArrayView<uint8> Frame, Wire::EDirection Direction);
    void Close();

    EPhase Phase() const { return Current; }
    const FWorldState* Visible() const { return Current == EPhase::Playing ? &State : nullptr; }
    int32 StagedCells() const { return Current == EPhase::Staging ? State.Cells.Num() : 0; }
    int32 StagedChunks() const { return Current == EPhase::Staging ? State.Chunks.Num() : 0; }
    uint32 ServerTick() const { return Tick; }

private:
    bool Dispatch(const Wire::FMessage& Message);
    bool Stage(const Wire::FMessage& Message);
    bool Create(const Wire::FEntity& Entity);

    bool Update(const Wire::FMessage& Message);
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
    bool bSealed = false;
    EPhase Current = EPhase::Connected;
    uint32 Tick = 0;
    FWorldState State;
};
}
