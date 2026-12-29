#include "MovementV1.h"
#include "NorthGateWorld.h"

namespace Voxilian
{
namespace
{
constexpr int32 Turn = 4096;
constexpr double CellSize = 32.;
constexpr double MaxStep = .25;

FIntVector Voxel(FVector Point)
{
    return {FMath::FloorToInt32(Point.X), FMath::FloorToInt32(Point.Y), FMath::FloorToInt32(Point.Z)};
}
}

FWalkInput FWalkInput::FromControls(FVector2D Axes, double Degrees, bool bRun)
{
    FWalkInput Input;
    if (Axes.Y > 0) { Input.Held |= Forward; }
    if (Axes.Y < 0) { Input.Held |= Back; }
    if (Axes.X > 0) { Input.Held |= Right; }
    if (Axes.X < 0) { Input.Held |= Left; }
    Input.Yaw = FMath::RoundToInt32(FRotator::ClampAxis(Degrees) * Turn / 360.) & (Turn - 1);
    Input.bRun = bRun;
    return Input;
}

FIntPoint FWalkState::Cell() const
{
    return {FMath::FloorToInt32(Feet.X / CellSize), FMath::FloorToInt32(Feet.Z / CellSize)};
}

bool FWalkState::Step(const FNorthGateWorld& World, FWalkInput Input)
{
    if (Input.Yaw >= Turn) { return false; }
    Yaw = Input.Yaw;
    Speed = 0;
    bBlocked = false;
    const int32 Forward = !!(Input.Held & FWalkInput::Forward) - !!(Input.Held & FWalkInput::Back);
    const int32 Right = !!(Input.Held & FWalkInput::Right) - !!(Input.Held & FWalkInput::Left);
    if (!Forward && !Right) { return true; }

    const double Angle = Yaw * 2. * UE_DOUBLE_PI / Turn;
    const double Sin = FMath::Sin(Angle), Cos = FMath::Cos(Angle);
    FVector Direction(Forward * Sin + Right * Cos, 0, Right * Sin - Forward * Cos);
    if (Forward && Right) { Direction.Normalize(); }
    Speed = Input.bRun && Input.bCanRun ? 70 : 35;
    const double Distance = (Speed / 10.) * (1. / Rate);
    const int32 Steps = FMath::CeilToInt32(Distance / MaxStep);
    const FVector Intended = Feet + Direction * Distance;
    const FVector Stride = (Intended - Feet) / Steps;

    // §5.4.4 resolves collision across cell edges. Keep each free substep,
    // even if the second half of a run hits a wall in the destination cell.
    for (int32 I = 0; I < Steps; ++I)
    {
        const FVector Next = Feet + Stride;
        if (World.MaterialAt(Voxel(Next)) != 0)
        {
            Speed = 0;
            bBlocked = true;
            break;
        }
        Feet = Next;
    }
    return true;
}

void FWalkClock::Reset(FVector At)
{
    State = {};
    Previous = State.Feet = At;
    Fraction = 0.;
}

FVector FWalkClock::ViewEye(const FNorthGateWorld& World, double Height) const
{
    const FVector Offset(0, Height, 0);
    FVector Eye = ViewFeet() + Offset;
    // Two clear point samples can straddle the corner of a post.
    if (World.MaterialAt(Voxel(Eye)) != 0) { Eye = State.Feet + Offset; }

    // Leave room for the 1 cm near plane at a wall, without changing feet
    // or snagging the camera on open grid lines. Include diagonal neighbours.
    constexpr double Margin = .025;
    const FIntVector Tile = Voxel(Eye);
    const FIntVector Low = Voxel(Eye - FVector(Margin, 0, Margin));
    const FIntVector High = Voxel(Eye + FVector(Margin, 0, Margin));
    for (int32 X = Low.X; X <= High.X; X++)
    {
        for (int32 Z = Low.Z; Z <= High.Z; Z++)
        {
            if (World.MaterialAt({X, Tile.Y, Z}) == 0) { continue; }
            if (X != Tile.X) { Eye.X = Tile.X + (X < Tile.X ? Margin : 1. - Margin); }
            if (Z != Tile.Z) { Eye.Z = Tile.Z + (Z < Tile.Z ? Margin : 1. - Margin); }
        }
    }
    return Eye;
}

void FWalkClock::Advance(const FNorthGateWorld& World, FWalkInput Input, double Seconds)
{
    if (Input.Yaw < Turn) { Advance(World, Seconds, [Input] { return Input; }); }
}

void FWalkClock::Advance(const FNorthGateWorld& World, double Seconds, TFunctionRef<FWalkInput()> NextInput)
{
    if (Seconds <= 0. || !FMath::IsFinite(Seconds)) { return; }
    // Limit catch-up after a stall. A long pause must not replay seconds
    // of stale keyboard input. Each accepted tick is still exactly 50 ms.
    Fraction += FMath::Min(Seconds, .25) * FWalkState::Rate;
    // Tick receives a float. Allow five nanoseconds of rounding at a boundary.
    while (Fraction >= 1. - 1.e-7)
    {
        Previous = State.Feet;
        State.Step(World, NextInput());
        Fraction = FMath::Max(0., Fraction - 1.);
    }
}
}
