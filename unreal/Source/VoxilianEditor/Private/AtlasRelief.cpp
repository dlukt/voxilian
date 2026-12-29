#include "AtlasRelief.h"

#include "Editor.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "Landscape.h"
#include "LandscapeDataAccess.h"
#include "LandscapeEdit.h"
#include "LandscapeEditLayer.h"
#include "LandscapeInfo.h"
#include "ScopedTransaction.h"

namespace Voxilian::Relief
{
static const FName LayerName(TEXT("Voxilian Relief"));

static FName OwnerTag(const ULandscapeEditLayerBase& Layer)
{
    return FName(TEXT("VoxilianRelief_") + Layer.GetGuid().ToString());
}

TArray<uint16> Heights(const TArray<FItem>& Items)
{
    // Native Landscape rows run east, columns north. Accumulate in metres,
    // quantize once at the end and leave the manual sculpt layer untouched.
    TArray<float> Grid;
    Grid.Init(0.f, (North + 1) * (East + 1));
    for (const FItem& Pin : Items)
    {
        if (!Pin.IsPin() || Pin.Radius <= 0 || !Pin.Rise) { continue; }
        const float Column = North * .5f - (Pin.Min.Z + .5f);
        const float Row = Pin.Min.X + .5f - WestEdge;
        const int32 R = Pin.Radius;
        const float R2 = float(R * R);
        const int32 MinI = FMath::Max(0, FMath::CeilToInt(Column - R));
        const int32 MaxI = FMath::Min(North, FMath::FloorToInt(Column + R));
        const int32 MinJ = FMath::Max(0, FMath::CeilToInt(Row - R));
        const int32 MaxJ = FMath::Min(East, FMath::FloorToInt(Row + R));
        for (int32 J = MinJ; J <= MaxJ; ++J)
        {
            for (int32 I = MinI; I <= MaxI; ++I)
            {
                const float D2 = FMath::Square(I - Column) + FMath::Square(J - Row);
                if (D2 >= R2) { continue; }
                // A zero slope at the rim keeps adjacent hills smooth.
                const float T = 1.f - D2 / R2;
                Grid[J * (North + 1) + I] += Pin.Rise * T * T;
            }
        }
    }
    TArray<uint16> Out;
    Out.Reserve(Grid.Num());
    for (float Metres : Grid)
    {
        Out.Add(LandscapeDataAccess::GetTexHeight(Metres));
    }
    return Out;
}

bool Initialize(ALandscape& Land)
{
    // The initial imported layer holds our height field. Artists get their
    // own editable layer above it. Ownership survives a level save/reload.
    ULandscapeEditLayerBase* Generated = Land.GetEditLayer(0);
    if (!Generated) { return false; }
    const int32 Manual = Land.CreateLayer(TEXT("Sculpt"));
    if (Manual == INDEX_NONE) { return false; }
    Generated->SetLayerName(LayerName, true);
    Generated->SetLocked(true, true);
    Land.Tags.AddUnique(OwnerTag(*Generated));
    return true;
}

bool Update(const TArray<FItem>& Items, FString& Status)
{
    UWorld* World = GEditor ? GEditor->GetEditorWorldContext().World() : nullptr;
    if (!World || GEditor->PlayWorld || World->WorldType != EWorldType::Editor || World->IsPartitionedWorld())
    {
        Status = TEXT("Return to the mainland level before updating terrain.");
        return false;
    }
    for (TActorIterator<ALandscape> It(World); It; ++It)
    {
        ALandscape& Land = **It;
        ULandscapeEditLayerBase* Layer = Land.GetEditLayer(LayerName);
        if (!Layer || !Land.ActorHasTag(OwnerTag(*Layer))) { continue; }
        ULandscapeInfo* Info = Land.GetLandscapeInfo();
        FIntRect Extent;
        const FTransform Expected(FQuat::Identity, Corner(), FVector(100.));
        if (!Info || !Info->GetLandscapeExtent(Extent) || Extent != FIntRect(0, 0, North, East)
            || !Land.GetActorTransform().Equals(Expected) || !Layer->IsLocked())
        {
            Status = TEXT("Update stopped. Check the original Landscape transform, size and locked relief layer.");
            return false;
        }
        const FScopedTransaction Transaction(NSLOCTEXT("Voxilian", "Relief", "Update Voxilian terrain pins"));
        Land.Modify();
        Layer->Modify();
        const TArray<uint16> Data = Heights(Items);
        {
            FLandscapeEditDataInterface Edit(Info, Layer->GetGuid());
            Edit.SetHeightData(0, 0, North, East, Data.GetData(), North + 1, false);
        }
        Land.RequestLayersContentUpdateForceAll(ELandscapeLayerUpdateMode::Update_All, true);
        Land.MarkPackageDirty();
        GEditor->RedrawLevelEditingViewports();
        Status = TEXT("Relief updated from pins. Save the Unreal level to keep it.");
        return true;
    }
    Status = TEXT("Create the World Builder Landscape first. Other landscapes stay untouched.");
    return false;
}
}
