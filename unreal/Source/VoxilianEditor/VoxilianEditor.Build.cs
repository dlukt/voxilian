using UnrealBuildTool;

public class VoxilianEditor : ModuleRules
{
    public VoxilianEditor(ReadOnlyTargetRules Target) : base(Target)
    {
        PCHUsage = PCHUsageMode.UseExplicitOrSharedPCHs;
        PrivateDependencyModuleNames.AddRange(new[] {
            "Core", "CoreUObject", "Engine", "InputCore", "Json", "Slate", "SlateCore", "Voxilian",
            "LevelEditor", "MainFrame", "WorkspaceMenuStructure", "UnrealEd", "Landscape", "Foliage", "RHI"
        });
    }
}
