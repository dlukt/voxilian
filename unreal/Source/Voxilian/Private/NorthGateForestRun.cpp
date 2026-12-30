#include "NorthGateForestRun.h"

#if UE_BUILD_DEVELOPMENT
namespace Voxilian::ForestRun
{
FWalkInput Input(int32 T)
{
    // One step is 17.5 cm. Steer on the grid while looking at the assets.
    // The turns leave room for all three approved positions of the rest.
    struct FLeg { int32 End; int32 Heading; };
    static constexpr int32 N = 0, E = 90, S = 180, W = 270, Hold = -1;
    static constexpr FLeg Legs[] = {
        {29, N}, {46, W}, {143, N}, {175, E}, {207, N},              // B, track, south entrance
        {235, Hold}, {247, E}, {317, Hold}, {327, W}, {360, Hold},   // seat and view west
        {391, N}, {423, W}, {551, N}, {571, Hold},                   // north exit to fork
        {611, W}, {671, Hold}, {711, E}, {735, Hold},                // west turn and far ridge
        {862, S}, {886, W}, {929, Hold}, {962, S}, {986, E},         // rock bank and gable
        {1114, S}, {1131, E}, {1160, S},                             // B to A, turn north
    };
    for (const FLeg& Leg : Legs)
    {
        if (T < Leg.End)
        {
            if (Leg.Heading == Hold) { break; }
            return FWalkInput::FromControls({0., 1.}, Leg.Heading, false);
        }
    }
    return {};
}

bool OnCourse(int32 T, const FWalkState& Walker)
{
    if (Walker.bBlocked != (T == 246 || T == 247)) { return false; }
    switch (T)
    {
    case 0:
    case 1160: return Walker.Feet.Equals({.5, 0., -25.5}, 1.e-6);
    case 29:
    case 1131: return Walker.Feet.Equals({.5, 0., -30.575}, 1.e-6);
    case 207: return Walker.Feet.Equals({3.125, 0., -53.15}, 1.e-6);
    case 247: return Walker.Feet.Equals({4.875, 0., -53.15}, 1.e-6);
    case 551: return Walker.Feet.Equals({-2.475, 0., -80.975}, 1.e-6);
    default: return true;
    }
}

FRotator View(double T)
{
    // Unwrapped headings keep the turning direction stable through north.
    struct FLook { double Tick; double Yaw; double Pitch; };
    static constexpr FLook Keys[] = {
        {0, 0, 0}, {29, 0, 0}, {100, 26, 6}, {143, 50, 11}, {175, 0, 4},
        {191, 5, 4}, {207, 10, 2}, {235, 90, -23}, {247, 90, -30},
        {317, -90, -3}, {360, 0, 1}, {391, -21, 2}, {406, -56, -4},
        {467, 2, 1}, {509, 18, 19}, {551, 62, 16}, {571, 0, 3},
        {611, -72, 4}, {631, -83, 14}, {671, 86, 8}, {711, 65, 12}, {735, 180, 0},
        {828, 157, 5}, {862, 183, -5}, {886, 239, -6}, {912, 280, 3},
        {929, 252, 5}, {960, 163, -8}, {986, 90, 8}, {1027, 177, 2},
        {1095, 160, 4}, {1131, 180, 0}, {1160, 185, 0}, {Lap, 360, 0},
    };
    for (int32 I = 1; I < UE_ARRAY_COUNT(Keys); ++I)
    {
        const FLook& A = Keys[I-1];
        const FLook& B = Keys[I];
        if (T <= B.Tick)
        {
            const double Mix = FMath::SmoothStep(A.Tick, B.Tick, T);
            return FRotator(FMath::Lerp(A.Pitch, B.Pitch, Mix), FMath::Lerp(A.Yaw, B.Yaw, Mix), 0.);
        }
    }
    return FRotator::ZeroRotator;
}
}
#endif
