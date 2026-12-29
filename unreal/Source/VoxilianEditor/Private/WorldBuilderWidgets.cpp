#include "WorldBuilder.h"

#include "Editor.h"
#include "Framework/Application/SlateApplication.h"
#include "Interfaces/IMainFrameModule.h"
#include "Misc/Paths.h"
#include "Styling/AppStyle.h"
#include "Widgets/Input/SButton.h"
#include "Widgets/Input/SCheckBox.h"
#include "Widgets/Input/SComboButton.h"
#include "Widgets/Input/SEditableTextBox.h"
#include "Widgets/Input/SMultiLineEditableTextBox.h"
#include "Widgets/Input/SNumericEntryBox.h"
#include "Widgets/Layout/SBorder.h"
#include "Widgets/Layout/SBox.h"
#include "Widgets/Layout/SScrollBox.h"
#include "Widgets/Layout/SSeparator.h"
#include "Widgets/SBoxPanel.h"
#include "Widgets/SWindow.h"
#include "Widgets/Text/STextBlock.h"

namespace Voxilian
{
namespace
{
const FLinearColor Aqua(.27f, .84f, .73f);
const FLinearColor Muted(.59f, .65f, .71f);

FText Text(const FString& Value) { return FText::FromString(Value); }
EVisibility When(bool bShow) { return bShow ? EVisibility::Visible : EVisibility::Collapsed; }

TSharedRef<SWidget> Button(const TCHAR* Label, const TCHAR* Tip, TFunction<void()> Action,
    TAttribute<bool> Enabled = true)
{
    return SNew(SButton).HAlign(HAlign_Center).ContentPadding(FMargin(3, 5))
        .NormalPaddingOverride(FMargin(0)).PressedPaddingOverride(FMargin(0, 1, 0, 0))
        .ToolTipText(Text(Tip)).IsEnabled(Enabled)
        .OnClicked_Lambda([Action = MoveTemp(Action)] { Action(); return FReply::Handled(); })
        [ SNew(STextBlock).Text(Text(Label)).Font(FCoreStyle::GetDefaultFontStyle(TEXT("Regular"), 9)) ];
}

TSharedRef<SWidget> Caption(const TCHAR* Label)
{
    return SNew(STextBlock).Text(Text(Label)).ColorAndOpacity(Muted).Font(FCoreStyle::GetDefaultFontStyle(TEXT("Bold"), 9));
}

TSharedRef<SWidget> Toggle(const TCHAR* Label, const TCHAR* Tip, bool* State, TFunction<void()> Changed)
{
    return SNew(SCheckBox).ToolTipText(Text(Tip))
        .IsChecked_Lambda([State] { return *State ? ECheckBoxState::Checked : ECheckBoxState::Unchecked; })
        .OnCheckStateChanged_Lambda([State, Changed = MoveTemp(Changed)](ECheckBoxState Value)
        {
            *State = Value == ECheckBoxState::Checked;
            Changed();
        })
        [ SNew(STextBlock).Text(Text(Label)) ];
}
}

void SWorldBuilder::Construct(const FArguments&)
{
    Plan = MakeShared<FPlan>();
    SAssignNew(Map, SAtlasPlan).Plan(Plan).OnGesture(this, &SWorldBuilder::Gesture);
    ChildSlot
    [
        SNew(SBorder).Padding(8).BorderImage(FAppStyle::GetBrush(TEXT("ToolPanel.GroupBorder")))
        [
            SNew(SScrollBox)
            + SScrollBox::Slot()[Toolbar()]
            + SScrollBox::Slot().Padding(0, 7)
            [
                SNew(SBox).MinDesiredHeight(32).VAlign(VAlign_Center)
                [
                    SNew(STextBlock).AutoWrapText(true)
                    .Text_Lambda([this] { return Text(Doc().Status); })
                    .ColorAndOpacity_Lambda([this] { return FSlateColor(Doc().bError ? FLinearColor(1,.43f,.27f) : Aqua); })
                ]
            ]
            + SScrollBox::Slot()[Tools()]
            + SScrollBox::Slot().Padding(0, 6)[SNew(SSeparator)]
            + SScrollBox::Slot()[Inspector()]
            + SScrollBox::Slot().Padding(0, 6)[SNew(SSeparator)]
            + SScrollBox::Slot()[SceneTools()]
        ]
    ];
    FEditorDelegates::OnMapOpened.AddSP(this, &SWorldBuilder::ChangeMap);
    FEditorDelegates::PostUndoRedo.AddSPLambda(this, [this] { ChangeMap(FString(), false); });
    auto& Main = FModuleManager::LoadModuleChecked<IMainFrameModule>("MainFrame");
    CloseEditorHandle = Main.RegisterCanCloseEditor(IMainFrameModule::FMainFrameCanCloseEditor::CreateSP(
        this, &SWorldBuilder::CanClose));
    RegisterActiveTimer(0.f, FWidgetActiveTimerDelegate::CreateLambda([this](double, float)
    {
        Open(FAtlasDocument::DraftDir() / TEXT("saltwind.json"));
        FAtlasScene::Focus(FVector::ZeroVector);
        return EActiveTimerReturnType::Stop;
    }));
}

TSharedRef<SWidget> SWorldBuilder::Toolbar()
{
    return SNew(SVerticalBox)
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)
        [
            SNew(SComboButton).OnGetMenuContent(this, &SWorldBuilder::FilesMenu)
            .ToolTipText_Lambda([this] { return Text(FPaths::GetCleanFilename(Doc().Path) +
                TEXT("\nOpen, reload, create or copy a draft in worldbuilding/")); })
            .ButtonContent()
            [
                SNew(STextBlock).OverflowPolicy(ETextOverflowPolicy::Ellipsis)
                .Text_Lambda([this]
                {
                    if (!Doc().Ready()) { return Text(TEXT("Open draft")); }
                    return Text((Doc().IsDirty() ? TEXT("* ") : TEXT("")) + FPaths::GetBaseFilename(Doc().Path));
                })
            ]
        ]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)
        [
            Button(TEXT("Save"), TEXT("Save the JSON draft (Ctrl+S in this panel)"), [this] { Doc().Save(Doc().Path); },
                TAttribute<bool>::CreateLambda([this] { return Doc().IsDirty(); }))
        ]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)
        [
            Button(TEXT("Undo"), TEXT("Undo a draft edit"), [this] { History(false); },
                TAttribute<bool>::CreateLambda([this] { return Doc().CanUndo(); }))
        ]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)
        [
            Button(TEXT("Redo"), TEXT("Restore an edit"), [this] { History(true); },
                TAttribute<bool>::CreateLambda([this] { return Doc().CanRedo(); }))
        ]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,5,0,0)
    [
        SNew(SHorizontalBox).Visibility_Lambda([this] { return When(bFileRow); })
        + SHorizontalBox::Slot().FillWidth(1)
        [
            SAssignNew(Filename, SEditableTextBox).HintText(Text(TEXT("my_waystation")))
        ]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)[Button(TEXT("Blank"), TEXT("New empty draft"), [this] { NewFile(false); })]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)[Button(TEXT("Copy"), TEXT("Save a new copy"), [this] { NewFile(true); })]
        + SHorizontalBox::Slot().AutoWidth().Padding(4,0,0,0)[Button(TEXT("×"), TEXT("Cancel"), [this] { bFileRow = false; })]
    ];
}

void SWorldBuilder::OpenPlan()
{
    if (const auto Existing = PlanWindow.Pin())
    {
        Existing->BringToFront(true);
        return;
    }
    // Both views share the document and cursor. The auxiliary window must
    // not keep the editor panel (or its transient scene) alive after close.
    const TWeakPtr<SWorldBuilder> Panel = SharedThis(this);
    auto Tool = [Panel](ETool Mode)
    {
        if (const auto Widget = Panel.Pin()) { Widget->StartTool(Mode); }
    };
    auto Window = SNew(SWindow)
        .Title(Text(TEXT("Voxilian · World plan")))
        .ClientSize(FVector2D(1024, 680))
        .MinWidth(420).MinHeight(350)
        [
            SNew(SVerticalBox)
            + SVerticalBox::Slot().AutoHeight().Padding(8)
            [
                SNew(SHorizontalBox)
                + SHorizontalBox::Slot().AutoWidth()
                    [Button(TEXT("Select"), TEXT("Select or move an item"), [Tool] { Tool(ETool::Select); })]
                + SHorizontalBox::Slot().AutoWidth().Padding(6,0)
                    [Button(TEXT("Box"), TEXT("Draw the current brush"), [Tool] { Tool(ETool::Box); })]
                + SHorizontalBox::Slot().AutoWidth()
                    [Button(TEXT("Pin"), TEXT("Mark a point of interest"), [Tool] { Tool(ETool::Pin); })]
                + SHorizontalBox::Slot().AutoWidth().Padding(6,0)
                    [Button(TEXT("Overview"), TEXT("Fit the full atlas"), [Panel]
                    {
                        if (const auto Widget = Panel.Pin()) { Widget->Overview(); }
                    })]
                + SHorizontalBox::Slot().FillWidth(1).VAlign(VAlign_Center)
                [
                    SNew(STextBlock).ColorAndOpacity(Aqua).OverflowPolicy(ETextOverflowPolicy::Ellipsis)
                        .Text_Lambda([P=Plan]
                        {
                            const TCHAR* Mode = P->Tool == ETool::Box ? TEXT("Box") :
                                P->Tool == ETool::Pin ? TEXT("Pin") : TEXT("Select");
                            return Text(FString::Printf(TEXT("%s   ·   X %d   Z %d   ·   %s"),
                                Mode, P->Cursor.X, P->Cursor.Y, *P->Inspect()));
                        })
                ]
            ]
            + SVerticalBox::Slot().FillHeight(1)
            [
                SNew(SAtlasPlan).Plan(Plan).OnGesture(this, &SWorldBuilder::Gesture)
                    .OnShortcut(this, &SWorldBuilder::OnKeyDown)
            ]
            + SVerticalBox::Slot().AutoHeight().Padding(8)
            [
                SNew(STextBlock).AutoWrapText(true).Text_Lambda([P=Plan] { return Text(P->Document.Status); })
            ]
        ];
    PlanWindow = Window;
    FSlateApplication::Get().AddWindow(Window);
}

TSharedRef<SWidget> SWorldBuilder::Tools()
{
    auto Mode = [this](const TCHAR* Name, ETool Tool)
    {
        return SNew(SButton).ContentPadding(FMargin(2,5)).HAlign(HAlign_Center)
            .NormalPaddingOverride(FMargin(0)).PressedPaddingOverride(FMargin(0, 1, 0, 0))
            .ButtonColorAndOpacity_Lambda([this, Tool]
            {
                return FSlateColor(Plan->Tool == Tool ? FLinearColor(.07f,.47f,.4f) : FLinearColor::White);
            })
            .OnClicked_Lambda([this, Tool] { StartTool(Tool); return FReply::Handled(); })
            [ SNew(STextBlock).Text(Text(Name)).Font(FCoreStyle::GetDefaultFontStyle(TEXT("Regular"), 9)) ];
    };
    auto Repaint = [this] { Map->Invalidate(EInvalidateWidgetReason::Paint); };
    return SNew(SVerticalBox)
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)[Mode(TEXT("Select"), ETool::Select)]
        + SHorizontalBox::Slot().FillWidth(1).Padding(3,0)[Mode(TEXT("Box"), ETool::Box)]
        + SHorizontalBox::Slot().FillWidth(1)[Mode(TEXT("Pin"), ETool::Pin)]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4,0,0)
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)
        [
            SNew(SComboButton).OnGetMenuContent(this, &SWorldBuilder::LocationsMenu)
                .ButtonContent()[SNew(STextBlock).Text(Text(TEXT("Go to")))]
        ]
        + SHorizontalBox::Slot().FillWidth(1).Padding(3,0)
            [Button(TEXT("Overview"), TEXT("Fit the full atlas"), [this] { Overview(); })]
        + SHorizontalBox::Slot().FillWidth(1)
            [Button(TEXT("Big plan"), TEXT("Open a second, resizable view of this plan"), [this] { OpenPlan(); })]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,6)[Map.ToSharedRef()]
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SBox).MinDesiredHeight(32).VAlign(VAlign_Center)
        [
            SNew(STextBlock).AutoWrapText(true).Text_Lambda([this]
            {
                return Text(FString::Printf(TEXT("X %d   Z %d    %s"), Plan->Cursor.X, Plan->Cursor.Y, *Plan->Inspect()));
            })
        ]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,6)
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Zones"), TEXT("Region bounds and flags"), &Plan->bZones, Repaint)]
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Spawns"), TEXT("Characters and hostile encounter radii"), &Plan->bPopulation, Repaint)]
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Collision"), TEXT("Red blocks movement at Y = 0"), &Plan->bCollision, Repaint)]
    ]
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(STextBlock).AutoWrapText(true).ColorAndOpacity(Muted).Text_Lambda([this]
        {
            if (Plan->Tool == ETool::Box) { return Text(TEXT("Drag a rectangle to place the brush below.")); }
            if (Plan->Tool == ETool::Pin) { return Text(TEXT("Click the plan to add a named note.")); }
            if (Plan->Selected != INDEX_NONE) { return Text(TEXT("Drag the selected item to move it. Right-drag pans.")); }
            return Text(TEXT("Click to focus or select. Wheel zooms, right-drag pans."));
        })
    ];
}

TSharedRef<SWidget> SWorldBuilder::Number(int32 Axis, bool bSize, const TCHAR* Label)
{
    return SNew(SNumericEntryBox<int32>).AllowSpin(false).MinDesiredValueWidth(30)
        .MinValue_Lambda([this, Axis, bSize]() -> TOptional<int32>
        {
            return bSize ? 1 : Doc().Atlas.Min[Axis];
        })
        .MaxValue_Lambda([this, Axis, bSize]() -> TOptional<int32>
        {
            return Doc().Atlas.Max[Axis] - (bSize ? Entry.Min[Axis] : Entry.Max[Axis] - Entry.Min[Axis]);
        })
        .Value_Lambda([this, Axis, bSize]() -> TOptional<int32>
        {
            return bSize ? Entry.Max[Axis] - Entry.Min[Axis] : Entry.Min[Axis];
        })
        .OnValueCommitted_Lambda([this, Axis, bSize](int32 Value, ETextCommit::Type)
        {
            FItem Edited = Entry;
            if (bSize)
            {
                Edited.Max[Axis] = Edited.Min[Axis] + Value;
            }
            else
            {
                const int32 Extent = Edited.Max[Axis] - Edited.Min[Axis];
                Edited.Min[Axis] = Value;
                Edited.Max[Axis] = Edited.Min[Axis] + Extent;
            }
            Replace(Edited);
        })
        .Label()[SNew(SBox).Padding(FMargin(4,0))[Caption(Label)]];
}

TSharedRef<SWidget> SWorldBuilder::Inspector()
{
    auto Selected = [this] { return When(Plan->Selected != INDEX_NONE); };
    auto Brush = [this] { return When(!Entry.IsPin()); };
    auto Pin = [this] { return When(Plan->Selected != INDEX_NONE && Entry.IsPin()); };
    auto ReliefField = [this](bool bRadius)
    {
        return SNew(SNumericEntryBox<int32>).AllowSpin(false).MinDesiredValueWidth(26)
            .MinValue(bRadius ? 0 : -64).MaxValue(bRadius ? 192 : 64)
            .ToolTipText(Text(bRadius ? TEXT("Falloff radius in metres. Zero clears relief.")
                : TEXT("Height in metres. Positive creates a hill, negative creates a hollow. Use Update relief to apply.")))
            .Value_Lambda([this, bRadius]() -> TOptional<int32> { return bRadius ? Entry.Radius : Entry.Rise; })
            .OnValueCommitted_Lambda([this, bRadius](int32 Value, ETextCommit::Type)
            {
                if (!Entry.IsPin() || Plan->Selected == INDEX_NONE) { return; }
                FItem Edited = Entry;
                if (bRadius)
                {
                    Edited.Radius = Value;
                    if (!Value) { Edited.Rise = 0; }
                }
                else
                {
                    Edited.Rise = Value;
                    if (Value && !Edited.Radius) { Edited.Radius = 12; }
                }
                Replace(MoveTemp(Edited));
            })
            .Label()[SNew(SBox).Padding(FMargin(4,0))[Caption(bRadius ? TEXT("Radius") : TEXT("Rise"))]];
    };
    return SNew(SVerticalBox)
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SComboButton).OnGetMenuContent(this, &SWorldBuilder::ItemsMenu)
        .ToolTipText(Text(TEXT("Select any draft brush or pin, including hidden layers")))
        .ButtonContent()
        [
            SNew(STextBlock).OverflowPolicy(ETextOverflowPolicy::Ellipsis).Text_Lambda([this]
            {
                if (Plan->Selected == INDEX_NONE)
                {
                    return Text(FString::Printf(TEXT("Draft items   ·   %d"), Doc().Atlas.Items.Num()));
                }
                return Text(FString::Printf(TEXT("%d   ·   %s"), Plan->Selected+1, *Entry.Name));
            })
        ]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4)
    [
        SNew(SEditableTextBox).Visibility_Lambda(Selected).HintText(Text(TEXT("Name")))
            .Text_Lambda([this] { return Text(Entry.Name); })
            .OnTextCommitted_Lambda([this](const FText& Name, ETextCommit::Type)
            {
                FItem Edited = Entry;
                Edited.Name = Name.ToString();
                Replace(Edited);
            })
    ]
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SHorizontalBox).Visibility_Lambda(Brush)
        + SHorizontalBox::Slot().FillWidth(1.45f)
        [
            SNew(SComboButton).OnGetMenuContent(this, &SWorldBuilder::MaterialsMenu)
            .ButtonContent()
            [
                SNew(SHorizontalBox)
                + SHorizontalBox::Slot().AutoWidth().Padding(0,0,4,0)
                [
                    SNew(SBox).WidthOverride(13).HeightOverride(13)
                    [
                        SNew(SBorder).BorderImage(FAppStyle::GetBrush(TEXT("WhiteBrush")))
                            .BorderBackgroundColor_Lambda([this] { return FSlateColor(Palette(Doc().Atlas.Materials.Find(Entry.Material))); })
                    ]
                ]
                + SHorizontalBox::Slot().FillWidth(1)
                [
                    SNew(STextBlock).Text_Lambda([this] { return Text(Entry.Material); })
                        .OverflowPolicy(ETextOverflowPolicy::Ellipsis)
                ]
            ]
        ]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0)[Number(1, false, TEXT("Y"))]
        + SHorizontalBox::Slot().FillWidth(1)[Number(1, true, TEXT("H"))]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4,0,0)
    [
        SNew(SHorizontalBox).Visibility_Lambda(Selected)
        + SHorizontalBox::Slot().FillWidth(1)[Number(0, false, TEXT("X"))]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[Number(2, false, TEXT("Z"))]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[SNew(SBox).Visibility_Lambda(Brush)[Number(0, true, TEXT("W"))]]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[SNew(SBox).Visibility_Lambda(Brush)[Number(2, true, TEXT("D"))]]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[SNew(SBox).Visibility_Lambda(Pin)[Number(1, false, TEXT("Y"))]]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4,0,0)
    [
        SNew(SHorizontalBox).Visibility_Lambda(Pin)
        + SHorizontalBox::Slot().FillWidth(1)[ReliefField(true)]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[ReliefField(false)]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4,0,0)
    [
        SNew(SBox).Visibility_Lambda(Pin).MinDesiredHeight(60).MaxDesiredHeight(135)
        [
            SNew(SMultiLineEditableTextBox).AutoWrapText(true).HintText(Text(TEXT("Add a worldbuilding note…")))
                .Text_Lambda([this] { return Text(Entry.Note); })
                .OnTextCommitted_Lambda([this](const FText& Note, ETextCommit::Type)
                {
                    FItem Edited = Entry;
                    Edited.Note = Note.ToString();
                    Replace(Edited);
                })
        ]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,4,0,0)
    [
        SNew(SHorizontalBox).Visibility_Lambda(Selected)
        + SHorizontalBox::Slot().FillWidth(1)[Button(TEXT("Earlier"), TEXT("Apply before the previous item"), [this] { ModifySelection(-1, false); })]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[Button(TEXT("Later"), TEXT("Apply after the next item"), [this] { ModifySelection(1, false); })]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[Button(TEXT("Copy"), TEXT("Duplicate one metre east"), [this] { ModifySelection(0, true); })]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)[Button(TEXT("Delete"), TEXT("Remove this item"), [this] { ModifySelection(0, false); })]
    ];
}

TSharedRef<SWidget> SWorldBuilder::SceneTools()
{
    auto Update = [this] { Refresh(); };
    return SNew(SVerticalBox)
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Atlas"), TEXT("Toggle transient reference geometry"), &Scene.bVisible, Update)]
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Floor"), TEXT("Hide the ground. On a Landscape the roads remain as guides."), &Scene.bFloor, Update)]
        + SHorizontalBox::Slot().FillWidth(1)[Toggle(TEXT("Surfaces"), TEXT("Use local materials when installed"), &Scene.bSurfaces, Update)]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,6)
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)[Button(TEXT("Focus"), TEXT("Return to the last point picked on the plan"), [this]
        {
            GoTo(FIntVector(Focused.X, 0, Focused.Y));
        })]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0)[Button(TEXT("Eye level"), TEXT("Face north from the last point picked on the plan"), [this]
        {
            FAtlasScene::Focus(FVector(Focused.X + .5, 0, Focused.Y + .5), true);
        })]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,0,0,6)
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)
        [
            Button(TEXT("Landscape"), TEXT("Create editable mainland terrain with separate relief and sculpt layers"),
                [this] { AddTerrain(); }, TAttribute<bool>::CreateLambda([this] { return Doc().Ready(); }))
        ]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)
        [
            Button(TEXT("Update relief"), TEXT("Apply the current terrain pins to the generated layer only"),
                [this] { UpdateRelief(); }, TAttribute<bool>::CreateLambda([this] { return Doc().Ready(); }))
        ]
    ]
    + SVerticalBox::Slot().AutoHeight()
    [
        SNew(SHorizontalBox)
        + SHorizontalBox::Slot().FillWidth(1)
        [
            Button(TEXT("Check routes"), TEXT("Check classic and procedural paths with the server loader"), [this] { Doc().Check(false); })
        ]
        + SHorizontalBox::Slot().FillWidth(1).Padding(4,0,0,0)
        [
            Button(TEXT("Export layer"), TEXT("Validate and write a separate TOML layer in Saved/WorldBuilder"), [this] { Doc().Check(true); })
        ]
    ]
    + SVerticalBox::Slot().AutoHeight().Padding(0,6,0,0)
    [
        Button(TEXT("Walk in Godot"), TEXT("Open an offline copy at the selected square, including unsaved edits."),
            [this] { Doc().Walk(Focused); }, TAttribute<bool>::CreateLambda([this] { return Doc().Ready(); }))
    ];
}
}
