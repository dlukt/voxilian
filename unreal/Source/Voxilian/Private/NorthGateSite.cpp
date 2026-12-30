#include "NorthGateSite.h"

#include "Components/DecalComponent.h"
#include "Components/InstancedStaticMeshComponent.h"
#include "Components/RectLightComponent.h"
#include "Components/StaticMeshComponent.h"
#include "Engine/StaticMesh.h"
#include "Engine/StaticMeshActor.h"
#include "EngineUtils.h"
#include "Materials/MaterialInterface.h"
#include "Misc/App.h"

ANorthGateSite::ANorthGateSite()
{
    auto* Origin = CreateDefaultSubobject<USceneComponent>(TEXT("SiteOrigin"));
    Origin->SetMobility(EComponentMobility::Static);
    SetRootComponent(Origin);
    SetActorEnableCollision(false);
}

#if WITH_EDITOR
void ANorthGateSite::RecordWoodlandRecipe(const FString& Recipe)
{
    Modify();
    WoodlandRecipe = Recipe;
}

bool ANorthGateSite::PlantGroup(UStaticMesh* Mesh, const TArray<FTransform>& Poses, int32 CullDistance)
{
    if (!IsValid(Mesh) || Poses.IsEmpty() || CullDistance < 0 ||
        !GetWorld() || GetWorld()->WorldType != EWorldType::Editor ||
        FindObjectFast<UObject>(this, Mesh->GetFName()))
    {
        return false;
    }
    Modify();
    auto* Group = NewObject<UInstancedStaticMeshComponent>(this, Mesh->GetFName(), RF_Transactional);
    Group->SetMobility(EComponentMobility::Static);
    Group->SetupAttachment(GetRootComponent());
    Group->SetStaticMesh(Mesh);
    Group->SetCollisionEnabled(ECollisionEnabled::NoCollision);
    Group->SetCanEverAffectNavigation(false);
    Group->SetCullDistances(0, CullDistance);
    AddInstanceComponent(Group);
    Group->RegisterComponent();
    Group->AddInstances(Poses, false, true, false);
    Woodland.Add(Group);
    return Group->GetInstanceCount() == Poses.Num();
}

bool ANorthGateSite::MountLantern(FName Name, FVector Location, float Lumens, float Radius)
{
    if (!GetWorld() || GetWorld()->WorldType != EWorldType::Editor || Name.IsNone() ||
        FindObjectFast<UObject>(this, Name) || Location.ContainsNaN() ||
        !FMath::IsFinite(Lumens) || Lumens <= 0.f || !FMath::IsFinite(Radius) || Radius <= 0.f)
    {
        return false;
    }
    Modify();
    auto* Light = NewObject<URectLightComponent>(this, Name, RF_Transactional);
    Light->SetMobility(EComponentMobility::Movable);
    Light->SetupAttachment(GetRootComponent());
    // Let the hood direct most of the light below the low oak ceilings.
    Light->SetWorldLocationAndRotation(Location, FRotator(-15., -90., 0.));
    Light->SetSourceWidth(26.f);
    Light->SetSourceHeight(38.f);
    Light->SetIntensityUnits(ELightUnits::Lumens);
    Light->SetIntensity(Lumens);
    Light->SetAttenuationRadius(Radius);
    Light->SetUseTemperature(true);
    Light->SetTemperature(3100.f);
    Light->SetCastShadows(true);
    AddInstanceComponent(Light);
    Light->RegisterComponent();
    return Light->IsRegistered();
}

bool ANorthGateSite::InlayShell(AStaticMeshActor* Stone, UMaterialInterface* Mineral)
{
    const FName Socket(TEXT("Fossil"));
    if (!GetWorld() || GetWorld()->WorldType != EWorldType::Editor ||
        !IsValid(Stone) || Stone->GetWorld() != GetWorld() || !IsValid(Mineral) ||
        !Stone->GetStaticMeshComponent()->DoesSocketExist(Socket) ||
        Stone->FindComponentByClass<UDecalComponent>())
    {
        return false;
    }
    Stone->Modify();
    auto* Shell = NewObject<UDecalComponent>(Stone, NAME_None, RF_Transactional);
    Shell->SetMobility(EComponentMobility::Static);
    Shell->SetupAttachment(Stone->GetStaticMeshComponent(), Socket);
    Shell->SetRelativeRotation(FRotator(0., 90., 0.));
    Shell->DecalSize = FVector(1., 5., 5.);
    Shell->SetFadeScreenSize(.004f);
    Shell->SetDecalMaterial(Mineral);
    Stone->AddInstanceComponent(Shell);
    Shell->RegisterComponent();
    return Shell->IsRegistered();
}
#endif

bool ANorthGateSite::HasGeometry() const
{
    if (Pieces.IsEmpty() || SiteMin.X >= SiteMax.X || SiteMin.Y >= SiteMax.Y || SiteMin.Z >= SiteMax.Z)
    {
        return false;
    }
    for (const AStaticMeshActor* Piece : Pieces)
    {
        if (!IsValid(Piece) || !Piece->GetStaticMeshComponent()->GetStaticMesh()) { return false; }
    }
    for (const UInstancedStaticMeshComponent* Group : Woodland)
    {
        if (!IsValid(Group) || !Group->GetStaticMesh() || Group->GetInstanceCount() == 0) { return false; }
    }
    return true;
}

const ANorthGateSite* ANorthGateSite::SelectForPlay(UWorld* World, const FString& Revision, bool bForceGreybox)
{
    // Do not display a stale bench if a newly exported draft has moved it.
    // The usual greybox is still available for playing a revised layout.
    TArray<ANorthGateSite*, TInlineAllocator<2>> Sites;
    for (TActorIterator<ANorthGateSite> It(World); It; ++It) { Sites.Add(*It); }
    if (!bForceGreybox && Sites.Num() == 1 && !Revision.IsEmpty() && Sites[0]->SnapshotHash.Equals(Revision)
        && Sites[0]->HasGeometry())
    {
#if WITH_EDITOR
        // A cold uncooked -game launch can show the fallback checkerboard on
        // the first approach. Finish only the site's materials before play.
        if (FApp::CanEverRender())
        {
            TSet<UMaterialInterface*> Ready;
            auto FinishMaterials = [&Ready](UStaticMeshComponent* Mesh)
            {
                for (int32 I = 0; I < Mesh->GetNumMaterials(); ++I)
                {
                    if (UMaterialInterface* Material = Mesh->GetMaterial(I); Material && !Ready.Contains(Material))
                    {
                        Material->EnsureIsComplete();
                        Ready.Add(Material);
                    }
                }
            };
            for (AStaticMeshActor* Piece : Sites[0]->Pieces) { FinishMaterials(Piece->GetStaticMeshComponent()); }
            for (UInstancedStaticMeshComponent* Group : Sites[0]->Woodland) { FinishMaterials(Group); }
        }
#endif
        return Sites[0];
    }
    for (ANorthGateSite* Site : Sites)
    {
        Site->SetActorHiddenInGame(true);
        for (AStaticMeshActor* Piece : Site->Pieces)
        {
            if (IsValid(Piece)) { Piece->SetActorHiddenInGame(true); }
        }
    }
    return nullptr;
}

void Voxilian::SplitAtSite(const ANorthGateSite* Site, FIntVector Min, FIntVector Max,
    TFunctionRef<void(FIntVector, FIntVector, bool)> Emit)
{
    if (!Site)
    {
        Emit(Min, Max, false);
        return;
    }
    for (int32 Axis = 0; Axis < 3; ++Axis)
    {
        if (Min[Axis] >= Site->SiteMax[Axis] || Max[Axis] <= Site->SiteMin[Axis])
        {
            Emit(Min, Max, false);
            return;
        }
    }
    for (int32 Axis = 0; Axis < 3; ++Axis)
    {
        if (Min[Axis] < Site->SiteMin[Axis])
        {
            FIntVector End = Max;
            End[Axis] = Site->SiteMin[Axis];
            Emit(Min, End, false);
            Min[Axis] = End[Axis];
        }
        if (Max[Axis] > Site->SiteMax[Axis])
        {
            FIntVector Start = Min;
            Start[Axis] = Site->SiteMax[Axis];
            Emit(Start, Max, false);
            Max[Axis] = Start[Axis];
        }
    }
    Emit(Min, Max, true);
}
