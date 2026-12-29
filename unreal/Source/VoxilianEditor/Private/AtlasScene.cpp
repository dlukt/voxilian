#include "AtlasScene.h"
#include "AtlasRelief.h"

#include "Components/InstancedStaticMeshComponent.h"
#include "Editor.h"
#include "Engine/StaticMesh.h"
#include "Engine/World.h"
#include "EngineUtils.h"
#include "Landscape.h"
#include "LandscapeInfo.h"
#include "LevelEditorViewport.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "Misc/PackageName.h"
#include "ScopedTransaction.h"

namespace Voxilian
{
FLinearColor Palette(int32 Material)
{
    // IDs from world.toml, with a colour fallback for every material.
    static const FColor Colors[] = {
        {21, 33, 45}, {110, 150, 88}, {224, 196, 146}, {140, 103, 78},
        {137, 147, 153}, {78, 93, 113}, {172, 92, 70}, {172, 168, 158},
        {47, 133, 154}, {185, 133, 87}, {115, 77, 52}, {49, 106, 76},
        {169, 167, 95}, {233, 193, 128}, {184, 87, 57}, {198, 129, 70},
        {138, 202, 212}, {223, 239, 244}, {161, 206, 232}, {81, 76, 87},
        {142, 128, 130}, {255, 103, 49}, {54, 46, 71}, {98, 228, 219},
        {179, 116, 229}, {220, 202, 172}, {92, 122, 76}, {98, 110, 124},
        {154, 77, 76}, {186, 128, 91}, {168, 153, 135}, {66, 94, 122}
    };
    return FLinearColor::FromSRGBColor(Colors[FMath::Clamp(Material, 0, int32(UE_ARRAY_COUNT(Colors)) - 1)]);
}

static UMaterialInterface* Surface(const FString& Name)
{
    // Each material ID is a replaceable visual slot. Missing art is normal
    // on a clean checkout and should never turn into a missing-asset warning.
    for (const TCHAR* Folder : {TEXT("/Game/Surfaces/"), TEXT("/Game/PreviewSurfaces/")})
    {
        const FString Package = FString(Folder) + TEXT("MI_") + Name;
        if (FPackageName::DoesPackageExist(Package))
        {
            return LoadObject<UMaterialInterface>(nullptr, *(Package + TEXT(".MI_") + Name));
        }
    }
    return nullptr;
}

void FAtlasScene::Clear()
{
    if (AActor* Actor = Preview.Get())
    {
        if (UWorld* World = Actor->GetWorld(); World && !World->bIsTearingDown)
        {
            World->DestroyActor(Actor, false, false);
        }
    }
    Preview.Reset();
}

bool FAtlasScene::Refresh(const FAtlas& Atlas)
{
    if (!GEditor || GEditor->PlayWorld)
    {
        return false;
    }
    UWorld* World = GEditor->GetEditorWorldContext().World();
    if (!World || World->WorldType != EWorldType::Editor || World->bIsTearingDown)
    {
        return false;
    }
    Clear();
    const bool bHasLandscape = !!TActorIterator<ALandscapeProxy>(World);
    if (bHasLandscape != bHadLandscape)
    {
        bHadLandscape = bHasLandscape;
        bFloor = !bHasLandscape;
    }
    if (!bVisible)
    {
        GEditor->RedrawLevelEditingViewports();
        return true;
    }
    UStaticMesh* Cube = LoadObject<UStaticMesh>(nullptr, TEXT("/Engine/BasicShapes/Cube.Cube"));
    UMaterialInterface* Plain = LoadObject<UMaterialInterface>(nullptr,
        TEXT("/Engine/BasicShapes/BasicShapeMaterial.BasicShapeMaterial"));
    if (!Cube || !Plain)
    {
        return false;
    }
    TArray<TArray<FTransform>> ByMaterial;
    ByMaterial.SetNum(Atlas.Materials.Num());
    auto Append = [&](int32 Id, FIntVector Min, FIntVector Max)
    {
        if (Min.X >= Max.X) { return; }
        const FVector A = ToUnreal(FVector(Min));
        FVector B = ToUnreal(FVector(Max));
        // Lift the reference paths just enough to avoid coplanar flicker.
        if (bHasLandscape && Max.Y == 0) { B.Z += 2.; }
        // Engine cube is centred, one metre per edge. North reverses Z.
        ByMaterial[Id].Emplace(FQuat::Identity, (A + B) * .5, (B - A).GetAbs() / 100.);
    };
    for (const FBlock& Box : Atlas.Blocks)
    {
        if (!bFloor && Box.Max.Y == 0 && (!bHasLandscape || Atlas.Materials[Box.Material] == TEXT("grass")))
        {
            if (bHasLandscape)
            {
                // The starter terrain spans X=[-203,427). Keep the detached
                // districts visible even where a merged floor crosses an edge.
                FIntVector Left = Box.Max, Right = Box.Min;
                Left.X = FMath::Min(Left.X, Relief::WestEdge);
                Right.X = FMath::Max(Right.X, Relief::EastEdge);
                Append(Box.Material, Box.Min, Left);
                Append(Box.Material, Right, Box.Max);
            }
            continue;
        }
        Append(Box.Material, Box.Min, Box.Max);
    }
    FActorSpawnParameters Spawn;
    Spawn.ObjectFlags = RF_Transient | RF_TextExportTransient | RF_DuplicateTransient;
    Spawn.bHideFromSceneOutliner = true;
    Spawn.bCreateActorPackage = false;
    Spawn.bTemporaryEditorActor = true;
    AActor* Actor = World->SpawnActor<AActor>(Spawn);
    if (!Actor)
    {
        return false;
    }
    Preview = Actor;
    Actor->bIsEditorOnlyActor = true;
    Actor->SetActorLabel(TEXT("Voxilian atlas preview"), false);
    auto* Root = NewObject<USceneComponent>(Actor, NAME_None, RF_Transient);
    Root->SetMobility(EComponentMobility::Static);
    Actor->SetRootComponent(Root);
    Root->RegisterComponent();
    for (int32 Id = 1; Id < ByMaterial.Num(); ++Id)
    {
        if (ByMaterial[Id].IsEmpty())
        {
            continue;
        }
        auto* Mesh = NewObject<UInstancedStaticMeshComponent>(Actor, NAME_None, RF_Transient);
        Mesh->SetupAttachment(Root);
        Mesh->SetMobility(EComponentMobility::Static);
        Mesh->SetStaticMesh(Cube);
        Mesh->SetCollisionEnabled(ECollisionEnabled::NoCollision);
        Mesh->SetCanEverAffectNavigation(false);
        Mesh->bSelectable = false;
        UMaterialInterface* Material = bSurfaces ? Surface(Atlas.Materials[Id]) : nullptr;
        if (!Material)
        {
            UMaterialInstanceDynamic* Tint = UMaterialInstanceDynamic::Create(Plain, Mesh);
            Tint->SetVectorParameterValue(TEXT("Color"), Palette(Id));
            Material = Tint;
        }
        Mesh->SetMaterial(0, Material);
        Mesh->AddInstances(ByMaterial[Id], false, false, false);
        Mesh->RegisterComponent();
    }
    GEditor->RedrawLevelEditingViewports();
    return true;
}

void FAtlasScene::Focus(FVector Point, bool bEyeLevel)
{
    FLevelEditorViewportClient* View = GCurrentLevelEditingViewportClient;
    if (!View || !View->IsPerspective())
    {
        return;
    }
    const FVector Target = ToUnreal(Point);
    const FVector Offset = bEyeLevel ? FVector(0, 0, 165) : FVector(-3550, -2350, 3150);
    View->SetViewLocation(Target + Offset);
    View->SetViewRotation(bEyeLevel ? FRotator(0, 0, 0) : (-Offset).Rotation());
    View->SetLookAtLocation(bEyeLevel ? Target + Offset + FVector(1000, 0, 0) : Target);
    View->Invalidate();
}

bool FAtlasScene::AddLandscape(const FAtlas& Atlas, FString& Message) const
{
    UWorld* World = GEditor ? GEditor->GetEditorWorldContext().World() : nullptr;
    if (!World || GEditor->PlayWorld || World->WorldType != EWorldType::Editor ||
        !World->GetPackage()->GetName().StartsWith(TEXT("/Game/")) || World->IsPartitionedWorld())
    {
        Message = TEXT("Use a saved, non-partitioned /Game level for the starter Landscape.");
        return false;
    }
    if (TActorIterator<ALandscapeProxy>(World))
    {
        Message = TEXT("This level already has a Landscape. Use Landscape mode to edit it.");
        return false;
    }
    const FScopedTransaction Transaction(NSLOCTEXT("Voxilian", "NewLandscape", "Add Voxilian mainland Landscape"));
    ALandscape* Land = World->SpawnActor<ALandscape>(Relief::Corner(), FRotator::ZeroRotator);
    if (!Land)
    {
        Message = TEXT("Could not create Landscape in the current level.");
        return false;
    }
    Land->SetActorLabel(TEXT("Mainland"));
    if (bSurfaces)
    {
        Land->LandscapeMaterial = Surface(TEXT("grass"));
    }
    Land->SetActorScale3D(FVector(100.));
    TMap<FGuid, TArray<uint16>> Heights;
    Heights.Add(FGuid(), Relief::Heights(Atlas.Items));
    TMap<FGuid, TArray<FLandscapeImportLayerInfo>> Weights;
    Weights.Add(FGuid());
    Land->Import(FGuid::NewGuid(), 0, 0, Relief::North, Relief::East, 1, Relief::Quads, Heights, TEXT(""), Weights,
        ELandscapeImportAlphamapType::Additive, TArrayView<const FLandscapeLayer>());
    Land->GetLandscapeInfo()->UpdateLayerInfoMap(Land);
    const bool bLayered = Relief::Initialize(*Land);
    Land->PostEditChange();
    Land->MarkPackageDirty();
    Message = bLayered ? TEXT("Mainland added. Press Shift+2, expand Edit Layers and select Sculpt.")
                       : TEXT("Landscape added without separate relief. Undo to remove it.");
    return true;
}
}
