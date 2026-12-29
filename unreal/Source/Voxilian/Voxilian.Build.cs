using UnrealBuildTool;

public class Voxilian : ModuleRules
{
    public Voxilian(ReadOnlyTargetRules Target) : base(Target)
    {
        PCHUsage = PCHUsageMode.UseExplicitOrSharedPCHs;
        PublicDependencyModuleNames.AddRange(new[] { "Core", "CoreUObject", "Engine" });
        PrivateDependencyModuleNames.Add("Json");
        if (Target.Type == TargetType.Game)
        {
            RuntimeDependencies.Add("$(ProjectDir)/Content/WorldData/NorthGate.vxw", StagedFileType.UFS);
        }
    }
}
