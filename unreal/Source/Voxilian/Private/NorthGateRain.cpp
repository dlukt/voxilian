#include "NorthGateRain.h"

#include "NorthGateWorld.h"

namespace Voxilian
{
namespace
{
constexpr FNorthGateWater Downpour{1.f, 1.f, 1.f};
constexpr FNorthGateWater Damp{0.f, .9f, .9f};
constexpr FColor OpenSky(0, 255, 0);

// The three responses share the same command time. First the stone darkens,
// then the ruts fill. Water stays on the ground after the last drops fall.
FNorthGateWater Respond(const FNorthGateWater& Start, bool bRain, float Seconds)
{
    auto Fade = [=](float Value, float Begin, float End)
    {
        return FMath::Lerp(Value, bRain ? 1.f : 0.f, FMath::SmoothStep(Begin, End, Seconds));
    };
    if (bRain)
    {
        return {Fade(Start.Drops, 0.f, 3.f), Fade(Start.Wet, .35f, 5.f), Fade(Start.Pools, 2.f, 7.f)};
    }
    return {Fade(Start.Drops, 0.f, 2.5f), Fade(Start.Wet, 2.5f, 13.f), Fade(Start.Pools, 2.f, 15.f)};
}
}

bool FNorthGateRain::Start(const FString& Preset)
{
    if (Preset != TEXT("Dry") && Preset != TEXT("Rain") && Preset != TEXT("AfterRain") && Preset != TEXT("Cycle"))
    {
        return false;
    }
    Time = Change = 0.;
    bCycle = Preset == TEXT("Cycle");
    bTransition = false;
    bTarget = Preset == TEXT("Rain");
    Current = bTarget ? Downpour : (Preset == TEXT("AfterRain") ? Damp : FNorthGateWater{});
    return true;
}

void FNorthGateRain::Toggle()
{
    bCycle = false;
    bTransition = true;
    From = Current;
    Change = Time;
    bTarget = !bTarget;
}

void FNorthGateRain::Advance(double Seconds)
{
    Time += Seconds;
    if (bCycle)
    {
        // The 28 s cycle fits a single 30 Hz A-D tour with all four holds.
        const double T = FMath::Fmod(Time, 28.);
        bTarget = T >= 2. && T < 12.;
        if (T < 2.) { Current = {}; }
        else if (bTarget) { Current = Respond({}, true, float(T - 2.)); }
        else { Current = Respond(Downpour, false, float(T - 12.)); }
    }
    else if (bTransition)
    {
        Current = Respond(From, bTarget, float(Time - Change));
    }
}

const TCHAR* FNorthGateRain::Name() const
{
    if (bTarget) { return TEXT("Rain"); }
    if (Current.Drops > 0.f) { return TEXT("Clearing"); }
    if (Current.Pools == 0.f && Current.Wet == 0.f) { return TEXT("Dry"); }
    return bCycle || bTransition ? TEXT("Drying") : TEXT("After rain");
}

FNorthGateCover::FNorthGateCover(const FNorthGateWorld& World)
{
    // Use the fitted snapshot, including moved roofs, town awnings and the
    // bridge across the gate. The same columns also work in the greybox.
    Extent = FIntRect(0, 0, 0, 0);
    for (const FWorldBox& Box : World.GetBoxes())
    {
        Extent.Union(FIntRect(Box.Min.X, Box.Min.Z, Box.Max.X, Box.Max.Z));
    }
    Pixels.Init(OpenSky, Extent.Area());
    constexpr uint8 Leaves = 11;
    for (const FWorldBox& Box : World.GetBoxes())
    {
        if (Box.Max.Y <= 0) { continue; }
        for (int32 Z = Box.Min.Z; Z < Box.Max.Z; ++Z)
        {
            for (int32 X = Box.Min.X; X < Box.Max.X; ++X)
            {
                auto& Texel = Pixels[(Z - Extent.Min.Y) * Extent.Width() + X - Extent.Min.X];
                if (Box.Material == Leaves) { Texel.G = 162; }
                else { Texel.R = FMath::Max(Texel.R, uint8(Box.Max.Y)); }
            }
        }
    }
}

FColor FNorthGateCover::At(int32 X, int32 Z) const
{
    if (!Extent.Contains(FIntPoint(X, Z))) { return OpenSky; }
    return Pixels[(Z - Extent.Min.Y) * Extent.Width() + X - Extent.Min.X];
}
}
