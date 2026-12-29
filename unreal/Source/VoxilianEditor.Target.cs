using UnrealBuildTool;

public class VoxilianEditorTarget : TargetRules
{
    public VoxilianEditorTarget(TargetInfo Target) : base(Target)
    {
        Type = TargetType.Editor;
        DefaultBuildSettings = BuildSettingsVersion.V8;
        IncludeOrderVersion = EngineIncludeOrderVersion.Unreal5_9;
        ExtraModuleNames.AddRange(new[] { "Voxilian", "VoxilianEditor" });
    }
}
