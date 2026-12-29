#pragma once

#include "AtlasDocument.h"

namespace Voxilian
{
FLinearColor Palette(int32 Material);

class FAtlasScene
{
public:
    bool bVisible = true;
    bool bFloor = true;
    bool bSurfaces = true;

    void Clear();
    bool Refresh(const FAtlas& Atlas);
    static void Focus(FVector Point, bool bEyeLevel = false);
    bool AddLandscape(const FAtlas& Atlas, FString& Message) const;
    AActor* GetActor() const { return Preview.Get(); }

private:
    TWeakObjectPtr<AActor> Preview;
    bool bHadLandscape = false;
};
}
