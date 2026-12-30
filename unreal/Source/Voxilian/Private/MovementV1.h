#pragma once

#include "CoreMinimal.h"

namespace Voxilian
{
class FNorthGateWorld;
using FBlockedTile = TFunctionRef<bool(FIntVector)>;

struct FWalkInput
{
    enum : uint8 { Forward = 1, Back = 2, Left = 4, Right = 8 };
    uint8 Held = 0;
    uint16 Yaw = 0;
    bool bRun = false;
    bool bCanRun = true;

    static FWalkInput FromControls(FVector2D Axes, double Degrees, bool bRun);
};

// Keep simulation positions in world metres. Unreal centimetres and
// interpolation are presentation details and never feed the next step.
struct FWalkState
{
    static constexpr int32 Rate = 20;
    FVector Feet = FVector::ZeroVector;
    uint16 Yaw = 0;
    uint8 Speed = 0; // decimetres per second
    bool bBlocked = false;

    bool Step(const FNorthGateWorld& World, FWalkInput Input);
    bool Step(FBlockedTile Solid, FWalkInput Input);
    FVector ViewEye(FBlockedTile Solid, FVector ViewFeet, double Height) const;
    FIntPoint Cell() const;
};

int32 WalkTicks(double& Fraction, double Seconds);

class FWalkClock
{
public:
    void Reset(FVector At);
    void Advance(const FNorthGateWorld& World, FWalkInput Input, double Seconds);
    void Advance(const FNorthGateWorld& World, double Seconds, TFunctionRef<FWalkInput()> NextInput);
    const FWalkState& Current() const { return State; }
    double FrameFraction() const { return Fraction; }
    FVector ViewFeet() const { return FMath::Lerp(Previous, State.Feet, Fraction); }
    FVector ViewEye(const FNorthGateWorld& World, double Height) const;

private:
    FWalkState State;
    FVector Previous = FVector::ZeroVector;
    double Fraction = 0.;
};
}
