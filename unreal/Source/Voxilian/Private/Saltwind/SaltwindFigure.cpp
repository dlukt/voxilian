#include "SaltwindFigure.h"

#include "Protocol/VoxilianProtocol.h"
#include "VoxelGeometry.h"
#include "Materials/MaterialInstanceDynamic.h"
#include "ProceduralMeshComponent.h"
#include <initializer_list>

namespace
{
// Painted miniatures for the replay. All dimensions below are centimetres
// relative to the feet or to the joint of a rigid moving part.
constexpr uint32 Brass = 0xeec47c, Hide = 0x633825, Boot = 0x352529;
constexpr uint32 Linen = 0xe2c697, Trim = 0xb97643, Ink = 0x271f23;

struct FRing
{
    double Z, Depth, Width, Offset = 0.;
};

struct FPaint
{
    TArray<FVector> P, N;
    TArray<int32> Indices;

    void Triangle(FVector A, FVector B, FVector C)
    {
        const int32 At = P.Num();
        const FVector Normal = FVector::CrossProduct(B - A, C - A).GetSafeNormal();
        P.Append({A, B, C});
        N.Append({Normal, Normal, Normal});
        Indices.Append({At, At + 2, At + 1});
    }
};

struct FMiniature
{
    TMap<uint32, FPaint> Paints;

    void Shape(uint32 Color, FVector Base, std::initializer_list<FRing> Rings,
        FVector Up = FVector::UpVector, int32 Sides = 12)
    {
        auto& Surface = Paints.FindOrAdd(Color);
        const FVector Across = FMath::Abs(Up.Y) < .99 ? FVector::RightVector : FVector::ForwardVector;
        const FVector U = FVector::CrossProduct(Across, Up).GetSafeNormal();
        const FVector V = FVector::CrossProduct(Up, U);
        auto Center = [&](const FRing& Ring) { return Base + Up * Ring.Z + U * Ring.Offset; };
        auto Point = [&](const FRing& Ring, double A)
        {
            return Center(Ring) + U * (FMath::Cos(A) * Ring.Depth) + V * (FMath::Sin(A) * Ring.Width);
        };
        for (int32 I = 0; I < Sides; ++I)
        {
            const double A = 2. * UE_DOUBLE_PI * I / Sides, B = 2. * UE_DOUBLE_PI * (I + 1) / Sides;
            const auto* Ring = Rings.begin();
            FVector P = Point(*Ring, A), Q = Point(*Ring, B);
            Surface.Triangle(Center(*Ring), Q, P);
            while (++Ring != Rings.end())
            {
                const FVector R = Point(*Ring, A), S = Point(*Ring, B);
                Surface.Triangle(P, Q, S);
                Surface.Triangle(P, S, R);
                P = R;
                Q = S;
            }
            Surface.Triangle(Center(*(Rings.end() - 1)), P, Q);
        }
    }

    void Rod(uint32 Color, FVector A, FVector B, double Radius, double Top)
    {
        Shape(Color, A, {{0, Radius, Radius}, {(B - A).Size(), Top, Top}}, (B - A).GetSafeNormal(), 8);
    }

    USceneComponent* Attach(AActor* Owner, UMaterialInterface* Plain, FVector At) const
    {
        auto* Mesh = NewObject<UProceduralMeshComponent>(Owner);
        Mesh->SetupAttachment(Owner->GetRootComponent());
        Mesh->SetRelativeLocation(At);
        Mesh->SetCollisionEnabled(ECollisionEnabled::NoCollision);
        Mesh->SetCanEverAffectNavigation(false);
        for (const auto& Pair : Paints)
        {
            const auto& Part = Pair.Value;
            const int32 Id = Mesh->GetNumSections();
            Mesh->CreateMeshSection(Id, Part.P, Part.Indices, Part.N, {}, {}, {}, false);
            auto* Tint = UMaterialInstanceDynamic::Create(Plain, Mesh);
            const uint32 C = Pair.Key;
            const FColor RGB(uint8(C >> 16), uint8(C >> 8), uint8(C));
            Tint->SetVectorParameterValue(TEXT("Color"), FLinearColor::FromSRGBColor(RGB));
            Mesh->SetMaterial(Id, Tint);
        }
        Mesh->RegisterComponent();
        return Mesh;
    }
};

void Boots(FMiniature& Part)
{
    Part.Shape(0x413640, FVector::ZeroVector, {{-54, 6, 6}, {-42, 7, 7, 2}, {-30, 8, 8, 2}, {-2, 10, 9.5}, {6, 9, 8}});
    Part.Shape(Boot, FVector::ZeroVector, {{-89, 14, 6.5, 6}, {-84, 14, 6.5, 6}, {-81, 11, 6.5, 3},
        {-75, 7, 6}, {-63, 8.5, 7.5, -1}, {-52, 9, 8}});
    Part.Shape(Hide, FVector::ZeroVector, {{-56, 9.5, 8.5}, {-50, 10, 9}, {-49, 9, 8}});
    Part.Shape(Trim, FVector::ZeroVector, {{-78, 8.3, 6.8}, {-76, 8.3, 6.8}});
}

void Sleeve(FMiniature& Part, uint32 Coat, bool bBow)
{
    Part.Shape(Coat, FVector::ZeroVector, {{-32, 6.5, 6, -2}, {-18, 7, 7}, {-7, 9, 8}, {1, 8, 7}, {6, 5, 4}});
    Part.Shape(Trim, FVector::ZeroVector, {{-12, 8.5, 8}, {-9, 9, 8}});
    const FVector Hand(bBow ? 22. : 8., 0, bBow ? -39. : -52.);
    const FVector Elbow(-2, 0, -30);
    Part.Rod(Hide, Elbow, Hand, 6.6, 4.7);
    Part.Rod(Brass, Elbow + .72 * (Hand - Elbow), Elbow + .8 * (Hand - Elbow), 5.7, 5.7);
    Part.Shape(Boot, Hand, {{-8, 3, 3}, {-5, 5, 4}, {3, 5, 4}, {5, 3, 3}});
    if (!bBow) { return; }
    FVector Last = Hand;
    for (double Sign : {-1., 1.})
    {
        Last = Hand;
        for (int32 I = 1; I <= 8; ++I)
        {
            const double T = I / 8.;
            const FVector Tip = Hand + FVector(-19 * T * T, 0, Sign * 67 * T);
            Part.Rod(I == 8 ? Brass : Trim, Last, Tip, 1.5 - T * .6, 1.5 - T * .6);
            Last = Tip;
        }
    }
    Part.Rod(Linen, Hand + FVector(-19, 0, -67), Last, .14, .14);
}

void Quiver(FMiniature& Part)
{
    Part.Rod(Hide, {-14, -12, 86}, {-19, 16, 143}, 6, 8);
    Part.Rod(Brass, {-19, 15, 141}, {-19, 16, 143}, 8.5, 8.5);
    for (int32 I = 0; I < 7; ++I)
    {
        const FVector A(-20. + (I % 3) * 2., 12. + I * 1.5, 139.);
        const FVector B = A + FVector(-4., 10. + I, 24. + (I * 3) % 8);
        Part.Rod(Trim, A, B, .55, .55);
        Part.Rod(I % 2 ? Linen : 0xb74f3a, A + (B - A) * .68, B, 1.65, .6);
    }
}

void Head(FMiniature& Part, bool bMira, bool bFletcher)
{
    const uint32 Skin = bMira ? 0xb9764e : bFletcher ? 0xce8d66 : 0x94593e;
    const uint32 Hair = bMira ? 0x8e4529 : bFletcher ? 0x58403a : Ink;
    const FVector Origin(0, 0, 0);
    Part.Shape(Skin, Origin, {{136, 6, 6}, {151, 6, 6}, {152, 8, 6.5, 2}, {160, 10, 8.5, 1},
        {170, 10, 8, .5}, {175, 6, 6}});
    Part.Shape(Hair, Origin, {{152, 7, 9, -5}, {167, 9, 10, -3}, {173, 11, 10}, {177, 6, 5}});
    Part.Shape(Skin, {11, 0, 161}, {{-2, 1.8, 1.6}, {0, 2., 1.5}, {4, .5, .5}});
    for (double Sign : {-1., 1.})
    {
        Part.Shape(Ink, {10.5, Sign * 3.2, 162}, {{-.6, .75, .85}, {.8, .75, .85}});
        Part.Rod(Hair, {11, Sign * 1.6, 163.6}, {9.3, Sign * 5.2, 164.5}, .6, .55);
        Part.Shape(Skin, {0, Sign * 8.3, 160}, {{-3, 1, 1}, {1, 2.4, 1.6}, {3, 1, 1}});
    }
    if (bMira)
    {
        Part.Shape(Hair, Origin, {{145, 7, 8, -8}, {163, 9, 10, -4}, {173, 10, 10}, {178, 6, 6, -2}});
        Part.Shape(Brass, {-13, 0, 151}, {{-2, 5, 5}, {1, 5, 5}});
        for (int32 I = 0; I < 8; ++I)
        {
            const double R = 5. - I * .28;
            Part.Shape(Hair, {-17. - I * .65, I % 2 ? -1. : 1., 147. - I * 4.},
                {{-4, R * .7, R * .7}, {0, R, R}, {3, R * .85, R * .85}});
        }
    }
    else
    {
        if (bFletcher)
        {
            Part.Shape(Hair, Origin, {{143, 1, 1, 9}, {151, 6, 7, 6}, {157, 5, 8, 6}});
            Part.Shape(0x356348, Origin, {{165, 12, 12}, {169, 14, 14, -2}, {177, 11, 11, -5}, {179, 6, 7, -6}});
            Part.Rod(Brass, {0, -11, 167}, {-16, -14, 184}, 1.7, .4);
        }
        else
        {
            Part.Shape(Hide, Origin, {{167, 17, 16}, {169, 17, 16}, {170, 11, 11}, {179, 8, 8}});
            Part.Shape(Trim, Origin, {{169, 12, 12}, {172, 11, 11}});
        }
    }
}
}

ASaltwindFigure::ASaltwindFigure()
{
    SetRootComponent(CreateDefaultSubobject<USceneComponent>(TEXT("Feet")));
}

void ASaltwindFigure::Dress(const Voxilian::Wire::FEntity& Entity, UMaterialInterface* Plain, uint32 Traveler)
{
    const bool bMira = Entity.Entity == 1;
    const bool bFletcher = Entity.Kind == 3 && Entity.Proto == 2022;
    LiveCoat = Traveler;
    const uint32 Coat = bMira ? 0x266474 : bFletcher ? 0x50724a : Traveler ? Traveler : 0xb84533;
    FMiniature Body;
    const auto O = FVector::ZeroVector;
    Body.Shape(Coat, O, {{67, 18, 22}, {94, 13, 16}, {109, 13, 16}, {130, 16, 21}, {139, 13, 19}, {144, 9, 10}});
    Body.Shape(Trim, O, {{68, 18, 22.5}, {71, 18, 22.5}});
    Body.Shape(Hide, O, {{94, 14, 17}, {101, 14, 17}});
    Body.Shape(Brass, {14, 0, 98}, {{-3, 1, 4}, {3, 1, 4}});
    Body.Shape(Linen, O, {{139, 12, 14}, {144, 11, 12}, {148, 10, 10}});
    Body.Shape(Hide, {4, -18, 86}, {{-5, 6, 3}, {6, 8, 5}, {12, 8, 4}});
    Body.Rod(Hide, {9, -15, 99}, {12, 12, 140}, 3., 3.);
    if (bMira || Traveler)
    {
        Body.Shape(Traveler ? Traveler : 0x224055, O, {{44, 5, 30, -23}, {82, 6, 24, -16}, {126, 5, 21, -14}, {141, 9, 20, -8}});
        Body.Shape(Brass, O, {{45, 5.2, 30.5, -23}, {47, 5.2, 30.5, -23}});
        Body.Shape(Coat, O, {{122, 18, 26, -3}, {138, 19, 24, -2}, {146, 10, 12}});
        Body.Shape(Brass, O, {{122, 18.5, 26.4, -3}, {124, 18.4, 26.3, -3}});
    }
    else if (bFletcher) { Quiver(Body); }
    Head(Body, bMira, bFletcher);
    Body.Attach(this, Plain, O);
    FMiniature Leg, Arm;
    Boots(Leg);
    Sleeve(Arm, Coat, false);
    LeftLeg = Leg.Attach(this, Plain, {0, -10, 89});
    RightLeg = Leg.Attach(this, Plain, {0, 10, 89});
    RightArm = Arm.Attach(this, Plain, {0, 22, 135});
    if (bFletcher)
    {
        FMiniature Bow;
        Sleeve(Bow, Coat, true);
        LeftArm = Bow.Attach(this, Plain, {0, -22, 135});
    }
    else { LeftArm = Arm.Attach(this, Plain, {0, -22, 135}); }
}

void ASaltwindFigure::Pose(const Voxilian::Wire::FEntity& Entity)
{
    SetActorLocationAndRotation(Voxilian::ToUnreal(FVector(Entity.Pos) / 1000.),
        FRotator(0., Entity.Angle * (360. / 4096.), 0.));
    const double Swing = Entity.Speed ? 27. * FMath::Sin(Entity.Pos.X * (UE_DOUBLE_PI / 910.)) : 0.;
    LeftLeg->SetRelativeRotation(FRotator(Swing, 0, 0));
    RightLeg->SetRelativeRotation(FRotator(-Swing, 0, 0));
    LeftArm->SetRelativeRotation(FRotator(-Swing * .66, 0, 0));
    RightArm->SetRelativeRotation(FRotator(Swing * .66, 0, 0));
}
