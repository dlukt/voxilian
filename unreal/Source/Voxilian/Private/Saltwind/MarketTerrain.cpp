#include "MarketTerrain.h"

#include "Client/ClientSession.h"
#include "VoxelGeometry.h"
#include "World/WorldV1.h"
#include "GameFramework/Actor.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "ProceduralMeshComponent.h"

namespace Voxilian::Client
{
namespace
{
struct FSurface
{
    TArray<FVector> Positions, Normals;
    TArray<FVector2D> UVs;
    TArray<int32> Triangles;
    TArray<FProcMeshTangent> Tangents;

    void Face(const FVector& Center, const FVector& Normal)
    {
        const FVector V = Normal.Z ? FVector(-Normal.Z, 0, 0) : FVector(0, 0, -1);
        const FVector U = FVector::CrossProduct(V, Normal);
        const FVector Start = Center + (Normal - U - V) * 50.;
        const int32 At = Positions.Num();
        for (const FVector& P : {Start, Start + U * 100., Start + (U + V) * 100., Start + V * 100.})
        {
            Positions.Add(P);
            Normals.Add(Normal);
            Tangents.Emplace(U, false);
            UVs.Emplace(FVector::DotProduct(P, U) * .01, FVector::DotProduct(P, V) * .01);
        }
        Triangles.Append({At, At + 2, At + 1, At, At + 3, At + 2});
    }
};

UMaterialInterface* Finish(AActor* Owner, UMaterialInterface* Plain, int32 Id)
{
    const TCHAR* Name = nullptr;
    switch (Id)
    {
    case 1: case 11: case 26: Name = TEXT("Moss"); break;
    case 2: case 3: case 30: Name = TEXT("Soil"); break;
    case 4: case 25: Name = TEXT("Limestone"); break;
    case 5: case 31: Name = TEXT("Slate"); break;
    case 7: Name = TEXT("Cobbles"); break;
    case 9: case 10: Name = TEXT("Oak"); break;
    case 15: Name = TEXT("Copper"); break;
    }
    if (Name)
    {
        const FString Path = FString::Printf(TEXT("/Game/Surfaces/Saltwind/MI_SW_%s.MI_SW_%s"), Name, Name);
        if (auto* Surface = LoadObject<UMaterialInterface>(nullptr, *Path)) { return Surface; }
    }
    auto* Swatch = UMaterialInstanceDynamic::Create(Plain, Owner);
    FLinearColor Color = Palette(Id) * .36f;
    Color.A = 1.f;
    Swatch->SetVectorParameterValue(TEXT("Color"), Color);
    return Swatch;
}
}

void FMarketTerrain::Build(FPatch& Patch, AActor& Actor, const FWorldState& World, FIntPoint Cell,
    UMaterialInterface* Plain, TArrayView<UMaterialInterface*> Finishes)
{
    using namespace WorldV1;
    auto* Mesh = NewObject<UProceduralMeshComponent>(&Actor);
    Mesh->SetupAttachment(Actor.GetRootComponent());
    Mesh->SetMobility(EComponentMobility::Static);
    Mesh->SetCollisionEnabled(ECollisionEnabled::NoCollision);
    Mesh->SetCanEverAffectNavigation(false);

    Mesh->SetCastShadow(false);
    FSurface Faces[32];
    FSurface Blockers;
    const FIntVector Directions[] = {{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}};
    for (uint32 Index = 0; Index < 4; ++Index)
    {
        const FIntPoint Key = ChunkKey(Cell, Index);
        const auto* Surface = World.Surface(Key);
        if (!Surface) { continue; }
        const auto& Bytes = *Surface;
        for (int32 I = 0; I < Volume; ++I)
        {
            const uint8 Id = Bytes[I];
            if (!Id) { continue; }
            const FIntVector Local(I % Edge, I / (Edge * Edge), (I / Edge) % Edge);
            const FIntVector Block = Local + FIntVector(Key.X * Edge, FloorY, Key.Y * Edge);
            for (const FIntVector& N : Directions)
            {
                const FIntVector Next = Local + N;
                if (Next.Y < 0) { continue; }
                if (Next.Y < Edge)
                {
                    if (Next.X >= 0 && Next.X < Edge && Next.Z >= 0 && Next.Z < Edge)
                    {
                        if (Bytes[Next.X + Edge * Next.Z + Edge * Edge * Next.Y]) { continue; }
                    }
                    else if (World.MaterialAt(FVector(Block + N)) > 0) { continue; }
                }
                const FVector Center = ToUnreal(FVector(Block) + FVector(.5));
                const FVector Normal = ToUnreal(FVector(N)) * .01;
                Faces[Id].Face(Center, Normal);
                if (Block.Y >= 0) { Blockers.Face(Center, Normal); }
            }
        }
    }
    for (int32 Id = 1; Id < UE_ARRAY_COUNT(Faces); ++Id)
    {
        const auto& Part = Faces[Id];
        if (Part.Positions.IsEmpty()) { continue; }
        const int32 Section = Mesh->GetNumSections();
        Mesh->CreateMeshSection(Section, Part.Positions, Part.Triangles, Part.Normals, Part.UVs, {}, Part.Tangents, false);
        if (!Finishes[Id]) { Finishes[Id] = Finish(&Actor, Plain, Id); }
        Mesh->SetMaterial(Section, Finishes[Id]);
    }
    Mesh->RegisterComponent();
    Patch.Mesh = Mesh;

    // Every visible face above the level floor is opaque. Draw that same
    // surface once per cell for shadows, independent of the finish count.
    // Flat ground only receives shadows in v1.
    if (!Blockers.Positions.IsEmpty())
    {
        auto* Shadow = NewObject<UProceduralMeshComponent>(&Actor);
        Shadow->SetupAttachment(Actor.GetRootComponent());
        Shadow->SetMobility(EComponentMobility::Static);
        Shadow->SetCollisionEnabled(ECollisionEnabled::NoCollision);
        Shadow->SetCanEverAffectNavigation(false);
        Shadow->SetHiddenInGame(true);
        Shadow->SetCastHiddenShadow(true);
        Shadow->CreateMeshSection(0, Blockers.Positions, Blockers.Triangles, Blockers.Normals, {}, {}, {}, false);
        Shadow->SetMaterial(0, Plain);
        Shadow->RegisterComponent();
        Patch.Shadow = Shadow;
    }
}

void FMarketTerrain::Sync(AActor& Actor, const FWorldState& World, UMaterialInterface* Plain)
{
    if (Revision && *Revision == World.TerrainRevision) { return; }
    if (!Revision) { AddWorldRoot(&Actor); }
    Revision = World.TerrainRevision;

    // Low four bits mark available chunks, high four mark a replacement
    // that changed the bytes. A matching 218 can keep the landing mesh.
    // Changed boundaries refresh adjacent faces as well.
    TMap<FIntPoint, uint64> Loaded;
    auto Mark = [&](FIntPoint Key, uint32 Shift)
    {
        Loaded.FindOrAdd({Key.X >> 1, Key.Y >> 1}) |= 1ull << (Shift + (Key.X & 1) + 2 * (Key.Y & 1));
    };
    for (const auto& Pair : World.Chunks) { Mark(Pair.Key, 0); }
    for (const auto& Pair : World.Landing) { Mark(Pair.Key, 0); }
    for (FIntPoint Key : World.ChangedLandings) { Mark(Key, 4); }
    auto Mask = [&](FIntPoint Cell)
    {
        return Loaded.FindRef(Cell)
            | Loaded.FindRef(Cell + FIntPoint(-1, 0)) << 8
            | Loaded.FindRef(Cell + FIntPoint(1, 0)) << 16
            | Loaded.FindRef(Cell + FIntPoint(0, -1)) << 24
            | Loaded.FindRef(Cell + FIntPoint(0, 1)) << 32;
    };
    for (auto It = Patches.CreateIterator(); It; ++It)
    {
        if (It.Value().Mask == Mask(It.Key())) { continue; }
        if (auto* Mesh = It.Value().Mesh.Get()) { Mesh->DestroyComponent(); }
        if (auto* Shadow = It.Value().Shadow.Get()) { Shadow->DestroyComponent(); }
        It.RemoveCurrent();
    }
    UMaterialInterface* Finishes[32] = {};
    for (FIntPoint Cell : World.Cells)
    {
        if (!Loaded.Contains(Cell) || Patches.Contains(Cell)) { continue; }
        auto& Patch = Patches.Add(Cell);
        Patch.Mask = Mask(Cell);
        Build(Patch, Actor, World, Cell, Plain, Finishes);
    }
}
}
