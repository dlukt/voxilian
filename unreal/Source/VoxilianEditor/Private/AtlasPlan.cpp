#include "AtlasPlan.h"

#include "AtlasScene.h"
#include "InputCoreTypes.h"
#include "Rendering/DrawElements.h"
#include "Styling/AppStyle.h"

namespace Voxilian
{
namespace
{
FVector2D XZ(FIntVector P) { return FVector2D(P.X, P.Z); }
bool Contains(FIntVector Min, FIntVector Max, FIntPoint P)
{
    return P.X >= Min.X && P.X < Max.X && P.Y >= Min.Z && P.Y < Max.Z;
}
FIntPoint Cell(FVector2D P) { return FIntPoint(FMath::FloorToInt(P.X), FMath::FloorToInt(P.Y)); }
const FLinearColor Highlight(.16f, .94f, .82f);
const FLinearColor Ink(.008f, .015f, .026f);
}

int32 FPlan::Pick(FIntPoint P) const
{
    const auto& Items = Document.Atlas.Items;
    for (int32 I = Items.Num() - 1; I >= 0; --I)
    {
        if (Contains(Items[I].Min, Items[I].Max, P))
        {
            return I;
        }
    }
    return INDEX_NONE;
}

bool FPlan::CanMove(FIntPoint Start) const
{
    const auto& Items = Document.Atlas.Items;
    return Tool == ETool::Select && Items.IsValidIndex(Selected) &&
        Contains(Items[Selected].Min, Items[Selected].Max, Start);
}

FIntPoint FPlan::Pointer(FVector2D Position, double PixelsPerMetre) const
{
    FIntPoint Result = Cell(Position);
    if (Tool != ETool::Select) { return Result; }
    // At atlas scale a metre is smaller than the pin glyph. Pick the
    // closest visible mark, but never snap placement or carving.
    double Closest = TNumericLimits<double>::Max();
    for (const FItem& Pin : Document.Atlas.Items)
    {
        if (!Pin.IsPin()) { continue; }
        const FVector2D Delta = (Position - XZ(Pin.Min) - FVector2D(.5)) * PixelsPerMetre;
        if (FMath::Abs(Delta.X) <= 4.5 && FMath::Abs(Delta.Y) <= 4.5 && Delta.SizeSquared() <= Closest)
        {
            Closest = Delta.SizeSquared();
            Result = FIntPoint(Pin.Min.X, Pin.Min.Z);
        }
    }
    return Result;
}

double FPlan::Scale(FVector2D Size) const
{
    // Fit the near-square town at street scale and the full, longer atlas
    // at overview scale, including when the dock is unusually wide.
    const double Height = FMath::Min(Width, Width * .45 + 44.);
    return FMath::Min(FMath::Max(1., Size.X) / Width, FMath::Max(1., Size.Y) / Height);
}

FString FPlan::Inspect() const
{
    const auto& A = Document.Atlas;
    FString Description;
    if (!Contains(A.Min, A.Max, Cursor))
    {
        return TEXT("Outside the atlas");
    }
    bool bBlocked = false;
    for (const FBlock& B : A.Blocks)
    {
        if (Contains(B.Min, B.Max, Cursor) && (!bCollision || B.Min.Y <= 0))
        {
            Description = A.Materials[B.Material];
            bBlocked |= B.Min.Y == 0;
        }
    }
    if (bBlocked) { Description += TEXT(" · blocked"); }
    const int32 Picked = Pick(Cursor);
    if (Picked != INDEX_NONE)
    {
        Description += TEXT(" · ") + A.Items[Picked].Name.Left(40);
    }
    for (const auto& M : A.Markers)
    {
        if (M.Position.X == Cursor.X && M.Position.Z == Cursor.Y)
        {
            Description += TEXT(" · ") + M.Name;
        }
    }
    if (bZones)
    {
        for (const auto& R : A.Regions)
        {
            if (Contains(R.Min, R.Max, Cursor))
            {
                Description += TEXT(" · ") + R.Name + TEXT(" ") + R.Info;
            }
        }
    }
    return Description;
}

void SAtlasPlan::Construct(const FArguments& Args)
{
    Plan = Args._Plan;
    Gesture = Args._OnGesture;
    Shortcut = Args._OnShortcut;
    SetClipping(EWidgetClipping::ClipToBounds);
    SetCursor(EMouseCursor::Crosshairs);
}

FVector2D SAtlasPlan::At(const FGeometry& G, const FPointerEvent& Event) const
{
    return Plan->Center + (G.AbsoluteToLocal(Event.GetScreenSpacePosition()) - G.GetLocalSize() * .5)
        / Plan->Scale(G.GetLocalSize());
}

FReply SAtlasPlan::OnMouseButtonDown(const FGeometry& G, const FPointerEvent& Event)
{
    const FKey Key = Event.GetEffectingButton();
    bPan = Key == EKeys::RightMouseButton || Key == EKeys::MiddleMouseButton;
    bDrag = Key == EKeys::LeftMouseButton;
    Last = G.AbsoluteToLocal(Event.GetScreenSpacePosition());
    Plan->Cursor = Anchor = Plan->Pointer(At(G, Event), Plan->Scale(G.GetLocalSize()));
    return (bPan || bDrag) ? FReply::Handled().CaptureMouse(SharedThis(this))
        .SetUserFocus(SharedThis(this), EFocusCause::Mouse) : FReply::Unhandled();
}

FReply SAtlasPlan::OnMouseMove(const FGeometry& G, const FPointerEvent& Event)
{
    const FVector2D P = G.AbsoluteToLocal(Event.GetScreenSpacePosition());
    if (bPan && HasMouseCapture())
    {
        Plan->Center -= (P - Last) / Plan->Scale(G.GetLocalSize());
    }
    Last = P;
    Plan->Cursor = Plan->Pointer(At(G, Event), Plan->Scale(G.GetLocalSize()));
    Invalidate(EInvalidateWidgetReason::Paint);
    return FReply::Handled();
}

FReply SAtlasPlan::OnMouseWheel(const FGeometry& G, const FPointerEvent& Event)
{
    const FVector2D Target = At(G, Event);
    Plan->Width = FMath::Clamp(Plan->Width * FMath::Pow(.8, Event.GetWheelDelta()), 6., 1500.);
    Plan->Center += Target - At(G, Event);
    Plan->Cursor = Plan->Pointer(Target, Plan->Scale(G.GetLocalSize()));
    Invalidate(EInvalidateWidgetReason::Paint);
    return FReply::Handled();
}

FReply SAtlasPlan::OnMouseButtonUp(const FGeometry& G, const FPointerEvent& Event)
{
    if (bDrag && HasMouseCapture() && G.IsUnderLocation(Event.GetScreenSpacePosition()))
    {
        Plan->Cursor = Plan->Pointer(At(G, Event), Plan->Scale(G.GetLocalSize()));
        Gesture.ExecuteIfBound(Anchor, Plan->Cursor);
    }
    bPan = bDrag = false;
    return FReply::Handled().ReleaseMouseCapture();
}

void SAtlasPlan::OnMouseCaptureLost(const FCaptureLostEvent&)
{
    bPan = bDrag = false;
}

int32 SAtlasPlan::OnPaint(const FPaintArgs&, const FGeometry& G, const FSlateRect&,
    FSlateWindowElementList& Draw, int32 Base, const FWidgetStyle&, bool) const
{
    const FVector2D Size = G.GetLocalSize();
    const double Scale = Plan->Scale(Size);
    const auto& Atlas = Plan->Document.Atlas;
    const auto* White = FAppStyle::GetBrush(TEXT("WhiteBrush"));
    const auto LabelFont = FCoreStyle::GetDefaultFontStyle(TEXT("Bold"), 8);
    auto Screen = [&](FVector2D P) { return Size * .5 + (P - Plan->Center) * Scale; };
    auto Fill = [&](int32 Z, FVector2D A, FVector2D B, FLinearColor Color)
    {
        A = A.ComponentMax(FVector2D::ZeroVector);
        B = B.ComponentMin(Size);
        if (A.X < B.X && A.Y < B.Y)
        {
            FSlateDrawElement::MakeBox(Draw, Base + Z, G.ToPaintGeometry(FVector2f(B - A),
                FSlateLayoutTransform(FVector2f(A))), White, ESlateDrawEffect::None, Color);
        }
    };
    auto Line = [&](int32 Z, TArray<FVector2f> Points, FLinearColor Color, float Thickness)
    {
        FSlateDrawElement::MakeLines(Draw, Base + Z, G.ToPaintGeometry(), MoveTemp(Points),
            ESlateDrawEffect::None, Color, true, Thickness);
    };
    auto Frame = [&](int32 Z, FVector2D A, FVector2D B, FLinearColor Color, float Thickness)
    {
        Line(Z, {FVector2f(A), FVector2f(B.X, A.Y), FVector2f(B), FVector2f(A.X, B.Y), FVector2f(A)}, Color, Thickness);
    };
    auto Label = [&](int32 Z, FVector2D P, const FString& Text, FLinearColor Color)
    {
        const auto Geometry = G.ToPaintGeometry(FVector2f(180, 16), FSlateLayoutTransform(FVector2f(P)));
        FSlateDrawElement::MakeText(Draw, Base + Z, Geometry, Text, LabelFont, ESlateDrawEffect::None, Color);
    };

    Fill(0, FVector2D::ZeroVector, Size, Ink);
    if (Scale <= 0 || !Plan->Document.Ready())
    {
        return Base;
    }
    // Boxes arrive bottom-to-top. Collision mode shows the floor plus only
    // the blocks crossing the server's foot plane, even under a solid roof.
    for (const auto& B : Atlas.Blocks)
    {
        if (Plan->bCollision && B.Min.Y > 0) { continue; }
        const FVector2D A = Screen(XZ(B.Min)), End = Screen(XZ(B.Max));
        if (End.X < 0 || End.Y < 0 || A.X > Size.X || A.Y > Size.Y) { continue; }
        FLinearColor Color = Palette(B.Material);
        if (Plan->bCollision)
        {
            Color = B.Min.Y == 0 ? FLinearColor(.29f, .075f, .055f) : FLinearColor(.085f, .24f, .21f);
        }
        else
        {
            Color *= B.Max.Y == 0 ? .62f : 1.f;
            Color.A = 1.f;
        }
        Fill(1 + B.Min.Y + 1, A, End, Color);
    }

    const int32 Step = Scale >= 9 ? 1 : (Scale >= 1.5 ? 8 : (Scale >= .6 ? 32 : 128));
    const FVector2D Start = Plan->Center - Size * (.5 / Scale);
    const FVector2D End = Plan->Center + Size * (.5 / Scale);
    for (int Axis = 0; Axis < 2; ++Axis)
    {
        for (int32 I = FMath::CeilToInt(Start[Axis] / Step) * Step; I < End[Axis]; I += Step)
        {
            FVector2D A = Start, B = End;
            A[Axis] = B[Axis] = I;
            Line(18, {FVector2f(Screen(A)), FVector2f(Screen(B))},
                FLinearColor(1.f, 1.f, 1.f, I % 32 == 0 ? .16f : .06f), 1.f);
        }
    }
    if (Plan->bZones)
    {
        for (const auto& Region : Atlas.Regions)
        {
            Frame(19, Screen(XZ(Region.Min)), Screen(XZ(Region.Max)), FLinearColor(1, .77f, .28f), 1.5f);
        }
    }
    auto Dot = [&](FVector2D P, FLinearColor Tint, double R)
    {
        const FVector2D D(R, R);
        Fill(20, P - D - FVector2D(1), P + D + FVector2D(1), Ink);
        Fill(21, P - D, P + D, Tint);
    };
    auto Circle = [&](FVector2D P, double Radius, FLinearColor Tint)
    {
        if (P.X + Radius < 0 || P.Y + Radius < 0 || P.X - Radius > Size.X || P.Y - Radius > Size.Y) { return; }
        TArray<FVector2f> Ring;
        Ring.Reserve(49);
        for (int32 I = 0; I <= 48; ++I)
        {
            const double T = I * UE_DOUBLE_PI / 24;
            Ring.Emplace(P + FVector2D(FMath::Cos(T), FMath::Sin(T)) * Radius);
        }
        Line(19, MoveTemp(Ring), Tint, 1.5f);
    };
    for (const FMarker& Marker : Atlas.Markers)
    {
        const bool bTown = Marker.Kind == TEXT("site") || Marker.Kind == TEXT("arrival");
        const bool bPortal = Marker.Kind == TEXT("portal");
        const bool bNode = Marker.Kind == TEXT("node");
        const bool bHostile = Marker.Kind == TEXT("hostile");
        if (!bTown && !bPortal && !bNode && !Plan->bPopulation) { continue; }
        const FVector2D P = Screen(XZ(Marker.Position) + FVector2D(.5));
        const FLinearColor Color = bPortal ? FLinearColor(.84f, .37f, 1) : bTown ? FLinearColor(1, .77f, .28f) :
            bNode ? FLinearColor(.24f, .73f, 1) : bHostile ? FLinearColor(1, .24f, .15f) : FLinearColor::White;
        if (bHostile && Marker.Radius > 0)
        {
            Circle(P, Scale * Marker.Radius, Color);
        }
        Dot(P, Color, bTown ? 3.5 : 2.);
        if (bTown && Scale > .70)
        {
            Label(22, P + FVector2D(7, -5), Marker.Name, Ink);
            Label(23, P + FVector2D(6, -6), Marker.Name, FLinearColor::White);
        }
    }
    for (int32 I = 0; I < Atlas.Items.Num(); ++I)
    {
        const FItem& Entry = Atlas.Items[I];
        const FVector2D A = Screen(XZ(Entry.Min)), B = Screen(XZ(Entry.Max));
        if (Entry.IsPin())
        {
            const FVector2D P = (A + B) * .5;
            Dot(P, Highlight, 4);
            if (Entry.Radius && Scale * Entry.Radius > 5)
            {
                const FLinearColor Color = Entry.Rise < 0 ? FLinearColor(.32f,.64f,1) : Highlight;
                Circle(P, Scale * Entry.Radius, Color);
                if (Entry.Rise && Scale * Entry.Radius > 35)
                {
                    const FString Rise = FString::Printf(TEXT("%+d m"), Entry.Rise);
                    Label(22, P + FVector2D(8,-6), Rise, Ink);
                    Label(23, P + FVector2D(7,-7), Rise, FLinearColor::White);
                }
            }
        }
        if (I == Plan->Selected)
        {
            Frame(24, A, B, FLinearColor::White, 2.5);
        }
    }
    if (bDrag && Plan->CanMove(Anchor) && Anchor != Plan->Cursor)
    {
        const auto& Moving = Atlas.Items[Plan->Selected];
        const FVector2D Delta(Plan->Cursor - Anchor);
        const FVector2D P = Screen(XZ(Moving.Min) + Delta), Q = Screen(XZ(Moving.Max) + Delta);
        Fill(25, P, Q, FLinearColor(.07f, .86f, .76f, .32f));
        Frame(26, P, Q, Highlight, 2.f);
    }
    else if (bDrag && Plan->Tool != ETool::Select)
    {
        const FIntPoint A = Plan->Tool == ETool::Pin ? Plan->Cursor : Anchor;
        const FVector2D P = Screen(FVector2D(A.ComponentMin(Plan->Cursor)));
        const FVector2D Q = Screen(FVector2D(A.ComponentMax(Plan->Cursor) + FIntPoint(1, 1)));
        Fill(25, P, Q, FLinearColor(.07f, .86f, .76f, .32f));
        Frame(26, P, Q, Highlight, 2.f);
        if (Plan->Tool == ETool::Box)
        {
            const FIntPoint D = Plan->Cursor - Anchor;
            const FString Dimensions = FString::Printf(TEXT("%d × %d m"), FMath::Abs(D.X)+1, FMath::Abs(D.Y)+1);
            const FVector2D Origin = (P - FVector2D(0,20)).ComponentMax(FVector2D(0));
            Fill(27, Origin, Origin + FVector2D(102,18), Ink);
            Label(28, Origin + FVector2D(4,2), Dimensions, Highlight);
        }
    }
    Fill(27, FVector2D(8, 8), FVector2D(30, 30), Ink);
    Label(28, FVector2D(15, 11), TEXT("N"), FLinearColor::White);
    const double Metres = Scale >= 10 ? 1 : (Scale >= 2 ? 8 : 32);
    Fill(27, FVector2D(8, Size.Y - 27), FVector2D(25 + Scale * Metres + 32, Size.Y - 7), Ink);
    Fill(28, FVector2D(14, Size.Y - 18), FVector2D(14 + Scale * Metres, Size.Y - 16), Highlight);
    Label(28, FVector2D(20 + Scale * Metres, Size.Y - 23), FString::Printf(TEXT("%.0f m"), Metres), FLinearColor::White);
    return Base + 28;
}
}
