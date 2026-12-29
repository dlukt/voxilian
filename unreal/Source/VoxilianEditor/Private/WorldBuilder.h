#pragma once

#include "AtlasPlan.h"
#include "AtlasScene.h"
#include "Widgets/SCompoundWidget.h"

class SEditableTextBox;
class SWindow;

namespace Voxilian
{
class SWorldBuilder final : public SCompoundWidget
{
public:
    SLATE_BEGIN_ARGS(SWorldBuilder) {}
    SLATE_END_ARGS()

    void Construct(const FArguments& Args);
    ~SWorldBuilder() override;
    bool CanClose();
    bool SupportsKeyboardFocus() const override { return true; }
    FReply OnKeyDown(const FGeometry& G, const FKeyEvent& Event) override;

private:
    TSharedPtr<FPlan> Plan;
    TSharedPtr<SAtlasPlan> Map;
    TWeakPtr<SWindow> PlanWindow;
    TSharedPtr<SEditableTextBox> Filename;
    FAtlasScene Scene;
    FDelegateHandle CloseEditorHandle;
    FIntPoint Focused = FIntPoint::ZeroValue;
    FItem Entry;
    int32 BaseY = 0;
    int32 Height = 3;
    FString Paint = TEXT("stone");
    bool bFileRow = false;

    FAtlasDocument& Doc() const { return Plan->Document; }
    void Open(FString Path);
    void NewFile(bool bCopy);
    void AfterEdit(int32 Index);
    void History(bool bRedo);
    void Select(int32 Index, bool bFocus);
    void StartTool(ETool Tool);
    void OpenPlan();
    void Overview();
    void Gesture(FIntPoint Start, FIntPoint End);
    void Replace(FItem Edited);
    void ModifySelection(int32 Delta, bool bDuplicate);
    void GoTo(FIntVector Pos, bool bEyeLevel = false);
    void Refresh();
    void ChangeMap(const FString&, bool);
    void AddTerrain();
    void UpdateRelief();
    TSharedRef<SWidget> FilesMenu();
    TSharedRef<SWidget> LocationsMenu();
    TSharedRef<SWidget> ItemsMenu();
    TSharedRef<SWidget> MaterialsMenu();
    TSharedRef<SWidget> Toolbar();
    TSharedRef<SWidget> Tools();
    TSharedRef<SWidget> Inspector();
    TSharedRef<SWidget> SceneTools();
    TSharedRef<SWidget> Number(int32 Axis, bool bSize, const TCHAR* Label);
};
}
