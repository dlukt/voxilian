#include "ClientSession.h"

namespace Voxilian::Client
{
namespace
{
// Keep the session-local palette in step with world/catalog.gd.
struct FTravelerColor { const TCHAR* Name; uint32 RGB; };
constexpr FTravelerColor TravelerColors[] = {
    {TEXT("Blue"), 0x456cc0}, {TEXT("Teal"), 0x348882}, {TEXT("Red"), 0xb1445e},
    {TEXT("Violet"), 0x8165b1}, {TEXT("Pine"), 0x3e767e}, {TEXT("Copper"), 0xc06837}
};

const uint32* VisibleCoat(const FWorldState& World, uint32 Handle)
{
    if (const auto* Stats = World.Stats.Find(Handle))
    {
        const auto* Flags = Stats->Find(14);
        const auto* Kind = Stats->Find(16);
        if ((Flags && (Flags->Value & (1 | 16 | 32 | 64 | 128))) ||
            (Kind && Kind->Value && Kind->Value != 1)) { return nullptr; }
    }
    return World.Travelers.Find(Handle);
}
}

FString FWorldState::Speaker(uint32 Handle) const
{
    if (Handle == Self) { return TEXT("You"); }
    const auto* Index = VisibleCoat(*this, Handle);
    if (!Index) { return TEXT("Nearby"); }
    const uint32 Cycle = *Index / UE_ARRAY_COUNT(TravelerColors);
    FString Label = FString(TravelerColors[*Index % UE_ARRAY_COUNT(TravelerColors)].Name) + TEXT(" traveler");
    if (Cycle) { Label += FString::Printf(TEXT(" %u"), Cycle + 1); }
    return Label;
}

uint32 FWorldState::Coat(uint32 Handle) const
{
    const auto* Index = VisibleCoat(*this, Handle);
    return Index ? TravelerColors[*Index % UE_ARRAY_COUNT(TravelerColors)].RGB : 0;
}

FMarketPack FWorldState::Pack() const
{
    FMarketPack Result;
    for (const auto& Pair : Inventory)
    {
        const auto& Item = Pair.Value;
        if (Item.Location != 0) { continue; }
        if (Item.Slot == TEXT("hand") && Item.Proto == 1) { Result.bMace = true; }
        if (Item.Slot != TEXT("pack")) { continue; }
        if (Item.Proto == 2) { Result.Coins += Item.Qty; }
        if (Item.Proto == 2201) { Result.Arrows += Item.Qty; }
    }
    return Result;
}

FArrowOffer FWorldState::Fletcher() const
{
    const auto* Owner = Entities.Find(Self);
    if (!Owner) { return {}; }
    FArrowOffer Offer;
    for (const auto& Pair : Shops)
    {
        const auto* Vendor = Entities.Find(Pair.Key);
        if (!Vendor || Vendor->Kind != 3 || Vendor->Proto != 2022 || !InView(Pair.Key)) { continue; }
        const auto* Arrows = Pair.Value.FindByPredicate([](const auto& Row) { return Row.Listing == FArrowOffer::Listing; });
        if (!Arrows || !Arrows->Qty || !Arrows->Price) { continue; }
        const FVector Delta = (FVector(Vendor->Pos) - FVector(Owner->Pos)) / 1000.;
        if (Offer.Vendor && (Delta.SizeSquared() > Offer.Offset.SizeSquared() ||
            (Delta.SizeSquared() == Offer.Offset.SizeSquared() && Pair.Key > Offer.Vendor))) { continue; }
        Offer = {Pair.Key, Arrows->Price, Arrows->Qty, FVector(-Delta.Z, Delta.X, Delta.Y)};
    }
    return Offer;
}

bool FArrowOffer::Facing(FRotator View) const
{
    // Intersect the crosshair with the standing figure. NPCs have no
    // physics collider. The server independently checks contact and sight.
    const FVector Ray = View.Vector();
    const double Along = FVector::DotProduct(Ray, FVector(Offset.X, Offset.Y, 0.));
    if (!InReach() || Along <= 0.) { return false; }
    const FVector Hit = Ray * (Along / Ray.SizeSquared2D());
    const double Height = 1.65 + Hit.Z - Offset.Z;
    return Height >= 0. && Height <= 1.9 && FVector::DistSquared2D(Hit, Offset) <= FMath::Square(.4);
}
}
