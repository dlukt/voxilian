#include "VoxelGeometry.h"

#include "Components/InstancedStaticMeshComponent.h"
#include "Engine/StaticMesh.h"
#include "GameFramework/Actor.h"
#include "Materials/MaterialInstanceDynamic.h"

namespace Voxilian
{
FTransform BoxTransform(FIntVector Min, FIntVector Max, double TopOffset)
{
    const FVector A = ToUnreal(FVector(Min));
    FVector B = ToUnreal(FVector(Max));
    B.Z += TopOffset;
    // The engine cube is centred, one metre per edge. North reverses Z.
    return FTransform(FQuat::Identity, (A + B) * .5, (B - A).GetAbs() / 100.);
}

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

void AddWorldRoot(AActor* Actor)
{
    auto* Root = NewObject<USceneComponent>(Actor, NAME_None, RF_Transient);
    Root->SetMobility(EComponentMobility::Static);
    Actor->SetRootComponent(Root);
    Root->RegisterComponent();
}

void AddBoxInstances(AActor* Actor, UStaticMesh* Cube, UMaterialInterface* Plain, int32 Id,
    const TArray<FTransform>& Instances, UMaterialInterface* Material)
{
    auto* Mesh = NewObject<UInstancedStaticMeshComponent>(Actor, NAME_None, RF_Transient);
    Mesh->SetupAttachment(Actor->GetRootComponent());
    Mesh->SetMobility(EComponentMobility::Static);
    Mesh->SetStaticMesh(Cube);
    Mesh->ComponentTags.Add(TEXT("Voxilian.Voxel"));
    Mesh->SetCollisionEnabled(ECollisionEnabled::NoCollision);
    Mesh->SetCanEverAffectNavigation(false);
#if WITH_EDITOR
    Mesh->bSelectable = false;
#endif
    if (!Material)
    {
        UMaterialInstanceDynamic* Tint = UMaterialInstanceDynamic::Create(Plain, Mesh);
        Tint->SetVectorParameterValue(TEXT("Color"), Palette(Id));
        Material = Tint;
    }
    Mesh->SetMaterial(0, Material);
    Mesh->AddInstances(Instances, false, false, false);
    Mesh->RegisterComponent();
}
}
