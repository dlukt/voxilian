#pragma once

#include "CoreMinimal.h"

namespace Voxilian
{
class FNorthGateWorld;

struct FNorthGateWater
{
    float Drops = 0.f;
    float Wet = 0.f;
    float Pools = 0.f;
};

class FNorthGateRain
{
public:
    bool Start(const FString& Preset);
    void Toggle();
    void Advance(double Seconds);
    const FNorthGateWater& Water() const { return Current; }
    const TCHAR* Name() const;
    float Phase() const { return float(FMath::Fmod(Time, 256.)); }

private:
    FNorthGateWater Current, From;
    double Time = 0., Change = 0.;
    bool bTarget = false, bCycle = false, bTransition = false;
};

// One texel per v1 column in the snapshot. Red is the solid cover height
// in metres. Green attenuates rain under leaves without sealing the forest.
struct FNorthGateCover
{
    explicit FNorthGateCover(const FNorthGateWorld& World);
    FIntRect Extent;
    TArray<FColor> Pixels;

    FColor At(int32 X, int32 Z) const;
};
}
