#include "WorldBuilder.h"

#include "Framework/Docking/LayoutExtender.h"
#include "Framework/Docking/TabManager.h"
#include "LevelEditor.h"
#include "Misc/CommandLine.h"
#include "Modules/ModuleManager.h"
#include "Styling/AppStyle.h"
#include "Widgets/Docking/SDockTab.h"
#include "WorkspaceMenuStructure.h"
#include "WorkspaceMenuStructureModule.h"

namespace Voxilian
{
static const FName BuilderId(TEXT("VoxilianWorldBuilder"));

class FEditorModule final : public IModuleInterface
{
public:
    void StartupModule() override
    {
        if (IsRunningCommandlet() || !GIsEditor)
        {
            return;
        }
        auto& Module = FModuleManager::LoadModuleChecked<FLevelEditorModule>("LevelEditor");
        Module.OnRegisterTabs().AddRaw(this, &FEditorModule::RegisterTabs);
        Module.OnRegisterLayoutExtensions().AddRaw(this, &FEditorModule::Layout);
        Module.OnLevelEditorCreated().AddRaw(this, &FEditorModule::EditorReady);
    }

    void ShutdownModule() override
    {
        if (auto* Module = FModuleManager::GetModulePtr<FLevelEditorModule>("LevelEditor"))
        {
            Module->OnRegisterTabs().RemoveAll(this);
            Module->OnRegisterLayoutExtensions().RemoveAll(this);
            Module->OnLevelEditorCreated().RemoveAll(this);
            if (const auto Manager = Module->GetLevelEditorTabManager())
            {
                Manager->UnregisterTabSpawner(BuilderId);
            }
        }
    }

private:
    void RegisterTabs(TSharedPtr<FTabManager> Manager)
    {
        Manager->RegisterTabSpawner(BuilderId, FOnSpawnTab::CreateRaw(this, &FEditorModule::Spawn))
            .SetDisplayName(NSLOCTEXT("Voxilian", "Builder", "World Builder"))
            .SetGroup(WorkspaceMenu::GetMenuStructure().GetLevelEditorCategory())
            .SetIcon(FSlateIcon(FAppStyle::GetAppStyleSetName(), "LevelEditor.Tabs.WorldPartition"));
    }

    void Layout(FLayoutExtender& Extender)
    {
        Extender.ExtendLayout(FTabId(LevelEditorTabIds::PlacementBrowser), ELayoutExtensionPosition::After,
            FTabManager::FTab(BuilderId, ETabState::ClosedTab));
    }

    void EditorReady(TSharedPtr<ILevelEditor>)
    {
        if (FParse::Param(FCommandLine::Get(), TEXT("VoxilianWorld")))
        {
            auto& Module = FModuleManager::GetModuleChecked<FLevelEditorModule>("LevelEditor");
            Module.GetLevelEditorTabManager()->TryInvokeTab(BuilderId);
        }
    }

    TSharedRef<SDockTab> Spawn(const FSpawnTabArgs&)
    {
        const auto Content = SNew(SWorldBuilder);
        return SNew(SDockTab)
            .TabRole(ETabRole::PanelTab)
            .OnCanCloseTab(SDockTab::FCanCloseTab::CreateSP(Content, &SWorldBuilder::CanClose))
            [Content];
    }
};
}

IMPLEMENT_MODULE(Voxilian::FEditorModule, VoxilianEditor)
