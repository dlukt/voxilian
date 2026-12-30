using UnrealBuildTool;

public class Voxilian : ModuleRules
{
    public Voxilian(ReadOnlyTargetRules Target) : base(Target)
    {
        PCHUsage = PCHUsageMode.UseExplicitOrSharedPCHs;
        PublicDependencyModuleNames.AddRange(new[] { "Core", "CoreUObject", "Engine" });
        PrivateDependencyModuleNames.AddRange(new[] { "EnhancedInput", "InputCore", "Json", "ProceduralMeshComponent", "Slate", "SlateCore" });
        if (Target.Type == TargetType.Game)
        {
            RuntimeDependencies.Add("$(ProjectDir)/Content/WorldData/NorthGate.vxw", StagedFileType.UFS);
            RuntimeDependencies.Add("$(ProjectDir)/Content/WorldData/Waystation.png",
                "$(ProjectDir)/../docs/media/saltwind-waystation-concept.png", StagedFileType.UFS);
            RuntimeDependencies.Add("$(ProjectDir)/Content/WorldData/Saltwind.hex",
                "$(ProjectDir)/../testdata/replay/saltwind.hex", StagedFileType.UFS);
        }
    }
}
