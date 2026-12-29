#include "WorldBuilder.h"
#include "AtlasRelief.h"

#include "Editor.h"
#include "Framework/MultiBox/MultiBoxBuilder.h"
#include "HAL/FileManager.h"
#include "InputCoreTypes.h"
#include "Interfaces/IMainFrameModule.h"
#include "Misc/FileHelper.h"
#include "Misc/MessageDialog.h"
#include "Misc/Paths.h"
#include "Widgets/Input/SEditableTextBox.h"
#include "Widgets/SWindow.h"

namespace Voxilian
{
SWorldBuilder::~SWorldBuilder()
{
    if (auto* Main = FModuleManager::GetModulePtr<IMainFrameModule>("MainFrame"))
    {
        Main->UnregisterCanCloseEditor(CloseEditorHandle);
    }
    FEditorDelegates::OnMapOpened.RemoveAll(this);
    FEditorDelegates::PostUndoRedo.RemoveAll(this);
    if (!IsEngineExitRequested())
    {
        if (const auto Window = PlanWindow.Pin()) { Window->RequestDestroyWindow(); }
        Scene.Clear();
    }
}

bool SWorldBuilder::CanClose()
{
    if (!Doc().IsDirty())
    {
        return true;
    }
    const auto Result = FMessageDialog::Open(EAppMsgType::YesNoCancel, EAppReturnType::Cancel,
        FText::FromString(TEXT("Save changes to ") + FPaths::GetCleanFilename(Doc().Path) +
            TEXT("? Choose No to discard the changes.")));
    if (Result == EAppReturnType::No)
    {
        Doc().ClearBackup();
        return true;
    }
    return Result == EAppReturnType::Yes && Doc().Save(Doc().Path);
}

void SWorldBuilder::Open(FString Path)
{
    if (CanClose() && Doc().Open(Path))
    {
        bFileRow = false;
        AfterEdit(INDEX_NONE);
    }
}

void SWorldBuilder::NewFile(bool bCopy)
{
    FString Slug = Filename->GetText().ToString().TrimStartAndEnd();
    Slug.RemoveFromEnd(TEXT(".json"));
    if (Slug.IsEmpty() || Slug.Len() > 48 || Slug[0] < 'a' || Slug[0] > 'z')
    {
        Doc().Fail(TEXT("Use a short lowercase file name, e.g. my_waystation."));
        return;
    }
    for (TCHAR C : Slug)
    {
        if (!(C >= 'a' && C <= 'z') && !(C >= '0' && C <= '9') && C != '_')
        {
            Doc().Fail(TEXT("Use a-z, digits and underscores only."));
            return;
        }
    }
    const FString File = FAtlasDocument::DraftDir() / (Slug + TEXT(".json"));
    if (FPaths::FileExists(File))
    {
        Doc().Fail(TEXT("That draft already exists. Choose a new name."));
        return;
    }
    if (bCopy)
    {
        if (!Doc().Save(File)) { return; }
    }
    else
    {
        if (!CanClose()) { return; }
        if (!FFileHelper::SaveStringToFile(FAtlas::Serialize({}), *File,
            FFileHelper::EEncodingOptions::ForceUTF8WithoutBOM, &IFileManager::Get(), FILEWRITE_NoReplaceExisting))
        {
            Doc().Fail(TEXT("Could not create a new draft."));
            return;
        }
        if (!Doc().Open(File)) { return; }
        AfterEdit(INDEX_NONE);
    }
    bFileRow = false;
}

void SWorldBuilder::ChangeMap(const FString&, bool)
{
    // Do not spawn during deserialization. The old transient actor goes away
    // with its level. Never re-use it in another editor world.
    RegisterActiveTimer(0.f, FWidgetActiveTimerDelegate::CreateLambda([this](double, float)
    {
        Refresh();
        return EActiveTimerReturnType::Stop;
    }));
}

void SWorldBuilder::Refresh()
{
    if (Doc().Ready() && !Scene.Refresh(Doc().Atlas))
    {
        Doc().Fail(TEXT("3D preview unavailable. Return to the level editor and refresh."));
    }
    Map->Invalidate(EInvalidateWidgetReason::Paint);
}

void SWorldBuilder::GoTo(FIntVector Pos, bool bEyeLevel)
{
    Focused = FIntPoint(Pos.X, Pos.Z);
    Plan->Center = FVector2D(Pos.X, Pos.Z);
    Plan->Width = FMath::Clamp(Plan->Width, 32., 80.);
    FAtlasScene::Focus(FVector(Pos), bEyeLevel);
    Map->Invalidate(EInvalidateWidgetReason::Paint);
}

void SWorldBuilder::Overview()
{
    Plan->Center = FVector2D::ZeroVector;
    Plan->Width = 1216;
}

void SWorldBuilder::StartTool(ETool Tool)
{
    Plan->Tool = Tool;
    Plan->Selected = INDEX_NONE;
    Entry = {};
    if (Tool == ETool::Box)
    {
        Entry.Material = Paint;
        Entry.Min.Y = BaseY;
        Entry.Max.Y = BaseY + Height;
    }
    Map->Invalidate(EInvalidateWidgetReason::Paint);
}

void SWorldBuilder::Select(int32 Index, bool bFocus)
{
    StartTool(ETool::Select);
    if (!Doc().Atlas.Items.IsValidIndex(Index)) { return; }
    Entry = Doc().Atlas.Items[Index];
    Plan->Selected = Index;
    if (!Entry.IsPin())
    {
        Paint = Entry.Material;
        BaseY = Entry.Min.Y;
        Height = Entry.Max.Y - Entry.Min.Y;
    }
    if (bFocus)
    {
        GoTo(Entry.Min + (Entry.Max - Entry.Min) / 2);
    }
}

void SWorldBuilder::AfterEdit(int32 Index)
{
    Select(Index, false);
    Refresh();
}

void SWorldBuilder::History(bool bRedo)
{
    if (Doc().Step(bRedo))
    {
        AfterEdit(INDEX_NONE);
    }
}

void SWorldBuilder::Gesture(FIntPoint Start, FIntPoint End)
{
    if (!Doc().Ready()) { return; }
    if (Plan->Tool == ETool::Select)
    {
        if (Start != End && Plan->CanMove(Start))
        {
            FItem Moved = Entry;
            const FIntVector Offset(End.X - Start.X, 0, End.Y - Start.Y);
            Moved.Min += Offset;
            Moved.Max += Offset;
            Replace(MoveTemp(Moved));
            if (!Doc().bError) { FAtlasScene::Focus(FVector(Entry.Min)); }
            return;
        }
        const int32 Index = Plan->Pick(End);
        Select(Index, false);
        Focused = End;
        FAtlasScene::Focus(FVector(End.X + .5, 0, End.Y + .5));
        return;
    }
    const bool bPin = Plan->Tool == ETool::Pin;
    const auto Min = bPin ? End : Start.ComponentMin(End);
    const auto Max = bPin ? End : Start.ComponentMax(End);
    auto Edited = Doc().Atlas.Items;
    const int32 FirstPin = Edited.IndexOfByPredicate([](const FItem& Item) { return Item.IsPin(); });
    const int32 Index = bPin || FirstPin == INDEX_NONE ? Edited.Num() : FirstPin;
    FItem NewItem;
    NewItem.Min = FIntVector(Min.X, bPin ? 0 : BaseY, Min.Y);
    NewItem.Max = FIntVector(Max.X + 1, bPin ? 1 : BaseY + Height, Max.Y + 1);
    NewItem.Material = bPin ? FString() : Paint;
    NewItem.Name = FString::Printf(TEXT("%s %d"), bPin ? TEXT("Note") : *Paint, Index + 1);
    Edited.Insert(NewItem, Index);
    if (Doc().Apply(Edited))
    {
        AfterEdit(Index);
        Focused = FIntPoint(NewItem.Min.X, NewItem.Min.Z);
        FAtlasScene::Focus(FVector(NewItem.Min));
    }
}

void SWorldBuilder::Replace(FItem Edited)
{
    if (Edited == Entry) { return; }
    if (!Doc().Atlas.Items.IsValidIndex(Plan->Selected))
    {
        if (!Edited.IsPin())
        {
            Paint = Edited.Material;
            BaseY = Edited.Min.Y;
            Height = Edited.Max.Y - BaseY;
            Entry = MoveTemp(Edited);
        }
        return;
    }
    auto Items = Doc().Atlas.Items;
    Items[Plan->Selected] = Edited;
    if (Doc().Apply(Items))
    {
        AfterEdit(Plan->Selected);
        Focused = FIntPoint(Entry.Min.X, Entry.Min.Z);
    }
}

void SWorldBuilder::ModifySelection(int32 Delta, bool bDuplicate)
{
    auto Items = Doc().Atlas.Items;
    int32 Index = Plan->Selected;
    if (!Items.IsValidIndex(Index)) { return; }
    if (bDuplicate)
    {
        FItem Copy = Items[Index];
        Copy.Name += TEXT(" copy");
        Copy.Min.X++;
        Copy.Max.X++;
        Items.Insert(Copy, ++Index);
    }
    else if (Delta)
    {
        if (!Items.IsValidIndex(Index + Delta) || Items[Index + Delta].IsPin() != Items[Index].IsPin())
        {
            return;
        }
        Items.Swap(Index, Index + Delta);
        Index += Delta;
    }
    else
    {
        Items.RemoveAt(Index);
        Index = INDEX_NONE;
    }
    if (Doc().Apply(Items))
    {
        AfterEdit(Index);
    }
}

FReply SWorldBuilder::OnKeyDown(const FGeometry& G, const FKeyEvent& Event)
{
    const FKey Key = Event.GetKey();
    if (Event.IsControlDown() && Key == EKeys::S && Doc().Ready()) { Doc().Save(Doc().Path); }
    else if (Event.IsControlDown() && Key == EKeys::Z) { History(Event.IsShiftDown()); }
    else if (Event.IsControlDown() && Key == EKeys::Y) { History(true); }
    else if (Key == EKeys::Escape) { StartTool(ETool::Select); }
    else { return SCompoundWidget::OnKeyDown(G, Event); }
    return FReply::Handled();
}

void SWorldBuilder::AddTerrain()
{
    if (FMessageDialog::Open(EAppMsgType::YesNo, EAppReturnType::No,
        NSLOCTEXT("Voxilian", "ConfirmLand", "Create a 567 × 630 m Landscape from terrain pins, with a separate Sculpt layer? This changes the current Unreal level only.")) != EAppReturnType::Yes)
    {
        return;
    }
    Doc().bError = !Scene.AddLandscape(Doc().Atlas, Doc().Status);
    if (!Doc().bError)
    {
        Scene.bFloor = false;
        Refresh();
    }
}

void SWorldBuilder::UpdateRelief()
{
    if (FMessageDialog::Open(EAppMsgType::YesNo, EAppReturnType::No,
        NSLOCTEXT("Voxilian", "ConfirmRelief", "Replace the locked Voxilian Relief heightmap with this draft's terrain pins? No raised or lowered pins means flat ground. Your separate Sculpt layer is preserved.")) == EAppReturnType::Yes)
    {
        Doc().bError = !Relief::Update(Doc().Atlas.Items, Doc().Status);
    }
}

TSharedRef<SWidget> SWorldBuilder::FilesMenu()
{
    FMenuBuilder Menu(true, nullptr);
    Menu.AddMenuEntry(FText::FromString(TEXT("New or save a copy…")), FText(), FSlateIcon(),
        FUIAction(FExecuteAction::CreateLambda([this] { bFileRow = true; })));
    Menu.AddMenuEntry(FText::FromString(TEXT("Reload from disk")), FText(), FSlateIcon(),
        FUIAction(FExecuteAction::CreateLambda([this] { Open(Doc().Path); })));
    for (const FString& Backup : Doc().Backups())
    {
        const FString Name = FPaths::GetBaseFilename(FPaths::GetBaseFilename(Backup));
        const FString Time = IFileManager::Get().GetTimeStamp(*Backup).ToString(TEXT("%Y-%m-%d %H:%M UTC"));
        Menu.AddMenuEntry(FText::FromString(TEXT("Recover ") + Name + TEXT(" · ") + Time),
            FText::FromString(TEXT("Restore to a new file without overwriting the original")), FSlateIcon(),
            FUIAction(FExecuteAction::CreateLambda([this, Backup, Name]
        {
            if (!CanClose()) { return; }
            const FString File = FAtlasDocument::DraftDir() /
                (Name + TEXT("_recovered_") + FGuid::NewGuid().ToString().Left(6).ToLower() + TEXT(".json"));
            if (Doc().Restore(Backup, File))
            {
                bFileRow = false;
                AfterEdit(INDEX_NONE);
            }
        })));
    }
    Menu.AddMenuSeparator();
    TArray<FString> Names;
    IFileManager::Get().FindFiles(Names, *(FAtlasDocument::DraftDir() / TEXT("*.json")), true, false);
    Names.Sort();
    for (const FString& File : Names)
    {
        Menu.AddMenuEntry(FText::FromString(File), FText(), FSlateIcon(),
            FUIAction(FExecuteAction::CreateSP(this, &SWorldBuilder::Open, FAtlasDocument::DraftDir() / File)));
    }
    return Menu.MakeWidget();
}

TSharedRef<SWidget> SWorldBuilder::LocationsMenu()
{
    FMenuBuilder Menu(true, nullptr);
    for (const auto& M : Doc().Atlas.Markers)
    {
        if (M.Kind == TEXT("hostile") && !Plan->bPopulation) { continue; }
        Menu.AddMenuEntry(FText::FromString(M.Name.Replace(TEXT("_"), TEXT(" "))),
            FText::FromString(M.Kind), FSlateIcon(), FUIAction(FExecuteAction::CreateSP(this, &SWorldBuilder::GoTo, M.Position, false)));
    }
    return Menu.MakeWidget();
}

TSharedRef<SWidget> SWorldBuilder::ItemsMenu()
{
    FMenuBuilder Menu(true, nullptr);
    for (int32 I = 0; I < Doc().Atlas.Items.Num(); I++)
    {
        const auto& Item = Doc().Atlas.Items[I];
        Menu.AddMenuEntry(FText::FromString(Item.Name), FText::FromString(Item.IsPin() ? Item.Note : Item.Material),
            FSlateIcon(), FUIAction(FExecuteAction::CreateSP(this, &SWorldBuilder::Select, I, true)));
    }
    return Menu.MakeWidget();
}

TSharedRef<SWidget> SWorldBuilder::MaterialsMenu()
{
    FMenuBuilder Menu(true, nullptr);
    for (const FString& Material : Doc().Atlas.Materials)
    {
        Menu.AddMenuEntry(FText::FromString(Material == TEXT("air") ? TEXT("air · carve") : Material),
            FText(), FSlateIcon(), FUIAction(FExecuteAction::CreateLambda([this, Material]
        {
            FItem Edited = Entry;
            Edited.Material = Material;
            Replace(Edited);
        })));
    }
    return Menu.MakeWidget();
}
}
