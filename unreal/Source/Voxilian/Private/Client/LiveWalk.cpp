#include "LiveWalk.h"

#include "ClientSession.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
namespace
{
FVector ConfirmedFeet(const FWorldState& World)
{
    return FVector(World.Entities.FindChecked(FWorldState::Self).Pos) / 1000.;
}

void StepLive(FWalkState& State, const FWorldState& World, FWalkInput Input)
{
    State.Step([&World](FIntVector Tile) { return World.MaterialAt(FVector(Tile)) != 0; }, Input);
}

bool CanRun(const FWorldState& World)
{
    const auto* Stats = World.Stats.Find(FWorldState::Self);
    const auto* Vigor = Stats ? Stats->Find(3) : nullptr;
    return !Vigor || Vigor->Value >= 10;
}
}

void FLiveWalk::Start(const FWorldState& World, double Now)
{
    *this = FLiveWalk();
    const auto& Owner = World.Entities.FindChecked(FWorldState::Self);
    Time = Now;
    Sequence = World.LastInput;
    Authority = Previous = State.Feet = ConfirmedFeet(World);
    LastSent.Yaw = State.Yaw = Owner.Angle;
    History.Reserve(Capacity);
}

FVector FLiveWalk::Eye(const FWorldState& World) const
{
    return State.ViewEye([&World](FIntVector Tile) { return World.MaterialAt(FVector(Tile)) != 0; },
        FMath::Lerp(Previous, State.Feet, Fraction), 1.65);
}

TOptional<Wire::FMove> FLiveWalk::Advance(const FWorldState& World, FWalkInput Input, double Now)
{
    const int32 Count = WalkTicks(Fraction, Now - Time);
    Time = Now;
    if (!Count) { return {}; }

    Input.bCanRun = CanRun(World);
    TOptional<Wire::FMove> Request;
    // The server holds the latest control until it consumes a new one.
    // Send at most once per 100 ms of real time, even on a slow frame.
    const bool bSettle = bUnsentStep || (StopSeq && Now >= RetryStop);
    // Allow one nanosecond for binary rounding at an exact boundary.
    if (Now + 1.e-9 >= NextSend && (Moving() || Input.Held || Input.Yaw != LastSent.Yaw || bSettle))
    {
        Request = Wire::FMove{++Sequence, Input.Held, uint8(Input.Held && Input.bRun), Input.Yaw};
        LastSent = Input;
        NextSend = Now + .1;
        bUnsentStep = false;
        // A dropped zero control would otherwise let the previous one
        // drive the player indefinitely. Retry at most once per second.
        if (Input.Held) { StopSeq.Reset(); }
        else
        {
            if (!StopSeq) { StopSeq = Sequence; }
            RetryStop = Now + 1.;
        }
    }
    else if (Input.Held)
    {
        // The camera is free to turn between packets. The held control
        // still steers at the heading the simulation actually received.
        if (Moving()) { Input.Yaw = LastSent.Yaw; }
        else { bUnsentStep = true; }
    }
    for (int32 I = 0; I < Count; ++I)
    {
        Previous = State.Feet;
        StepLive(State, World, Input);
        if (Moving() || Input.Held || Request)
        {
            if (History.Num() == Capacity)
            {
                History.RemoveAt(0, 1, EAllowShrinking::No);
                Match.Reset();
            }
            History.Add({Sequence, Input, State.Feet});
        }
    }
    return Request;
}

void FLiveWalk::Relocate(FVector Feet, bool bPortalSnapshot)
{
    State.Speed = 0;
    State.bBlocked = false;
    Authority = Previous = State.Feet = Feet;
    Match.Reset();
    // A portal 203 names the landing but lacks an input sequence. Retain
    // the controls until the next owner 205 identifies which to replay.
    bAwaitingLanding = bPortalSnapshot;
    if (!bPortalSnapshot) { History.Reset(); }
}

void FLiveWalk::Snapshot(const FWorldState& World)
{
    // An owner introduction can precede the coalescible movement frame.
    // It has no input sequence. Only settle a discontinuity here.
    const FVector Feet = ConfirmedFeet(World);
    if (FVector::Dist(Authority, Feet) < 12.) { return; }
    const bool bPortal = WorldV1::MatchesPortal(Authority, Feet);
    if (bPortal) { ++Transfers; }
    else { ++Rewinds; }
    Relocate(Feet, bPortal);
}

void FLiveWalk::Reconcile(const FWorldState& World, uint32 Tick)
{
    // Do not turn floating-point roundoff at exactly 50 cm into a rewind.
    constexpr double Threshold = .5 + 1.e-8;
    const FVector Actual = ConfirmedFeet(World);
    // The first stop or any newer stationary sample confirms rest,
    // including an earlier retry still in flight on a slow connection.
    const uint32 Anchor = World.LastInput;
    if (StopSeq && Anchor - *StopSeq < 0x80000000u) { StopSeq.Reset(); }
    const bool bDirect = WorldV1::MatchesPortal(Authority, Actual);
    if (bDirect) { ++Transfers; }
    const bool bLanding = bAwaitingLanding || bDirect;
    bAwaitingLanding = false;
    if (bLanding) { Match.Reset(); }
    Authority = Actual;
    // The four-second history cannot span a sequence wrap. Locate by
    // equality, then replay in insertion order, never numeric order.
    const int32 First = History.IndexOfByPredicate([Anchor](const FSample& S) { return S.Seq == Anchor; });
    if (First == INDEX_NONE)
    {
        if (bLanding) { Relocate(Actual); }
        else if (FVector::Dist(State.Feet, Actual) > Threshold)
        {
            ++Rewinds;
            Relocate(Actual);
        }
        else if (!Moving() && Anchor == Sequence) { Relocate(Actual); }
        return;
    }
    int32 Last = First;
    while (Last + 1 < History.Num() && History[Last + 1].Seq == Anchor) { ++Last; }

    // A held run may span several identical requests. Packet timing can
    // put the corresponding 20 Hz step on either side of a sequence
    // boundary. Only use that step if the whole interval has the same
    // control. Idle ticks cannot advance a fresh run.
    const uint32 Elapsed = Tick - MatchTick;
    const bool bRecent = Match.IsSet() && Elapsed <= Capacity;
    const int32 Target = bRecent && Match->Input.Held ? MatchOffset + int32(Elapsed) : INDEX_NONE;
    bool bSteady = History.IsValidIndex(Target);
    for (int32 I = 0; bSteady && I <= FMath::Max(First, Target); ++I)
    {
        const auto& A = History[I].Input;
        const auto& B = Match->Input;
        bSteady = A.Held == B.Held && A.Yaw == B.Yaw && A.bRun == B.bRun && A.bCanRun == B.bCanRun;
    }
    int32 Index = FMath::Clamp(Target, First, Last);
    MatchOffset = 0;
    if (bSteady)
    {
        // Retain every unacknowledged sample for a possible replay,
        // even when its identical input also matched a server tick.
        Index = FMath::Min(Target, Last);
        MatchOffset = Target - Index;
        Match = History[Target];
        Match->Seq = Anchor;
    }
    else if (bRecent && Match->Seq == Anchor)
    {
        FWalkState Held;
        Held.Feet = Match->Feet;
        for (uint32 I = 0; I < Elapsed; ++I) { StepLive(Held, World, Match->Input); }
        Match->Feet = Held.Feet;
    }
    else
    {
        Match = History[First];
        Match->Feet = History[Index].Feet;
    }
    MatchTick = Tick;
    const bool bRewind = !bLanding && FVector::Dist(Actual, Match->Feet) > Threshold;
    if (bLanding || bRewind || (!Moving() && Anchor == Sequence))
    {
        if (bRewind) { ++Rewinds; }
        if (bLanding)
        {
            State.Speed = 0;
            State.bBlocked = false;
        }
        // Only inputs newer than the acknowledged sequence may replay.
        Index = Last;
        MatchOffset = 0;
        Match->Feet = History[Index].Feet = State.Feet = Actual;
        for (int32 I = Index + 1; I < History.Num(); ++I)
        {
            StepLive(State, World, History[I].Input);
            History[I].Feet = State.Feet;
        }
        Previous = State.Feet;
    }
    History.RemoveAt(0, Index, EAllowShrinking::No);
}
}
