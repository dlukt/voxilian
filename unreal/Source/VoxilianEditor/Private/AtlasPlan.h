#pragma once

#include "AtlasDocument.h"
#include "Widgets/SLeafWidget.h"

namespace Voxilian
{
enum class ETool { Select, Box, Pin };

struct FPlan
{
    FAtlasDocument Document;
    FVector2D Center = FVector2D::ZeroVector;
    double Width = 80;
    FIntPoint Cursor = FIntPoint::ZeroValue;
    ETool Tool = ETool::Select;
    int32 Selected = INDEX_NONE;
    bool bZones = false;
    bool bPopulation = false;
    bool bCollision = false;

    int32 Pick(FIntPoint P) const;
    FIntPoint Pointer(FVector2D Position, double PixelsPerMetre) const;
    bool CanMove(FIntPoint Start) const;
    FString Inspect() const;
    double Scale(FVector2D Size) const;
};

DECLARE_DELEGATE_TwoParams(FPlanGesture, FIntPoint, FIntPoint)
DECLARE_DELEGATE_RetVal_TwoParams(FReply, FPlanKey, const FGeometry&, const FKeyEvent&)

class SAtlasPlan final : public SLeafWidget
{
public:
    SLATE_BEGIN_ARGS(SAtlasPlan) {}
        SLATE_ARGUMENT(TSharedPtr<FPlan>, Plan)
        SLATE_EVENT(FPlanGesture, OnGesture)
        SLATE_EVENT(FPlanKey, OnShortcut)
    SLATE_END_ARGS()

    void Construct(const FArguments& Args);
    bool SupportsKeyboardFocus() const override { return true; }
    bool ComputeVolatility() const override { return true; }
    FReply OnKeyDown(const FGeometry& G, const FKeyEvent& Event) override
    {
        return Shortcut.IsBound() ? Shortcut.Execute(G, Event) : FReply::Unhandled();
    }
    FVector2D ComputeDesiredSize(float) const override { return FVector2D(240, 260); }
    int32 OnPaint(const FPaintArgs&, const FGeometry&, const FSlateRect&, FSlateWindowElementList&,
        int32, const FWidgetStyle&, bool) const override;
    FReply OnMouseButtonDown(const FGeometry&, const FPointerEvent&) override;
    FReply OnMouseButtonUp(const FGeometry&, const FPointerEvent&) override;
    FReply OnMouseMove(const FGeometry&, const FPointerEvent&) override;
    FReply OnMouseWheel(const FGeometry&, const FPointerEvent&) override;
    void OnMouseCaptureLost(const FCaptureLostEvent&) override;

private:
    TSharedPtr<FPlan> Plan;
    FPlanGesture Gesture;
    FPlanKey Shortcut;
    bool bPan = false;
    bool bDrag = false;
    FVector2D Last;
    FIntPoint Anchor;
    FVector2D At(const FGeometry& G, const FPointerEvent& Event) const;
};
}
