#pragma once

#include "MovementV1.h"
#include "Protocol/VoxilianProtocol.h"

namespace Voxilian::Client
{
struct FWorldState;

// Authoritative positions stay in FWorldState, in millimetres. This copy
// is for immediate local movement and never travels back to the server.
class FLiveWalk
{
public:
    void Start(const FWorldState& World, double Now);
    TOptional<Wire::FMove> Advance(const FWorldState& World, FWalkInput Input, double Now);
    void Reconcile(const FWorldState& World, uint32 Tick);
    void Snapshot(const FWorldState& World);
    uint32 Corrections() const { return Rewinds; }
    uint32 Portals() const { return Transfers; }
    const FWalkState& Current() const { return State; }
    FVector Eye(const FWorldState& World) const;
    bool Moving() const { return LastSent.Held != 0; }
    uint32 InputSeq() const { return Sequence; }

private:
    struct FSample
    {
        uint32 Seq;
        FWalkInput Input;
        FVector Feet;
    };
    void Relocate(FVector Feet, bool bPortalSnapshot = false);
    static constexpr int32 Capacity = FWalkState::Rate * 4;
    TArray<FSample> History;
    TOptional<FSample> Match;
    uint32 MatchTick = 0;
    int32 MatchOffset = 0; // predicted step relative to the oldest retained sample
    uint32 Rewinds = 0, Transfers = 0;
    FVector Authority = FVector::ZeroVector;
    FWalkState State;
    FWalkInput LastSent;
    FVector Previous = FVector::ZeroVector;
    double Fraction = 0, Time = 0, NextSend = 0;
    uint32 Sequence = 0;
    bool bUnsentStep = false;
    bool bAwaitingLanding = false;
    TOptional<uint32> StopSeq;
    double RetryStop = 0;
};
}
