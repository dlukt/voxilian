#pragma once

#include "CoreMinimal.h"

namespace Voxilian
{
// World v1 axes in metres. Min is included, Max is excluded.
struct FWorldBox
{
    FIntVector Min, Max;
    uint8 Material;
};

class FNorthGateWorld
{
public:
    bool Load(FString& Error);
    int32 MaterialAt(FIntVector Voxel) const;
    const TArray<FWorldBox>& GetBoxes() const { return Boxes; }
    const FString& GetRevision() const { return Revision; }

private:
    bool LoadSnapshot(const FString& Path, const FString& Expected, const FString& DraftHash, FString& Error);
    bool Decode(const FString& Text, const FString& DraftHash, FString& Error);
    TArray<FWorldBox> Boxes;
    TArray<uint8> Voxels;
    FString Revision;

#if WITH_DEV_AUTOMATION_TESTS
    friend class FNorthGateDataTest;
#endif
};
}
