#include "NorthGateRain.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "Misc/AutomationTest.h"
#include "NorthGateWorld.h"

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateRainTest, "Voxilian.Runtime.NorthGateRain",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateRainTest::RunTest(const FString& Parameters)
{
    Voxilian::FNorthGateRain Rain;
    const auto& Water = Rain.Water();
    TestFalse(TEXT("unknown weather"), Rain.Start(TEXT("snow")));
    TestTrue(TEXT("start a shower"), Rain.Start(TEXT("Cycle")));
    Rain.Advance(2.);
    TestTrue(TEXT("dry approach"), Water.Drops == 0.f && Water.Wet == 0.f && Water.Pools == 0.f);
    Rain.Advance(1.5);
    TestTrue(TEXT("rain before pools"), Water.Drops > Water.Wet && Water.Wet > 0.f
        && Water.Pools == 0.f);
    Rain.Advance(8.5);
    TestTrue(TEXT("saturated ground"), Water.Drops == 1.f && Water.Wet == 1.f && Water.Pools == 1.f);
    Rain.Advance(4.);
    TestTrue(TEXT("drops stop before the pools drain"), Water.Drops == 0.f && Water.Pools > .8f
        && Water.Wet > .8f);
    Rain.Advance(11.);
    TestTrue(TEXT("dry return"), Water.Drops == 0.f && Water.Wet == 0.f && Water.Pools == 0.f);
    Rain.Advance(5.);
    const auto Second = Water;
    Rain.Start(TEXT("Cycle"));
    for (int32 I = 0; I < 120; ++I) { Rain.Advance(1. / 30.); }
    TestTrue(TEXT("frame rate independent"), FMath::IsNearlyEqual(Water.Drops, Second.Drops)
        && FMath::IsNearlyEqual(Water.Wet, Second.Wet) && FMath::IsNearlyEqual(Water.Pools, Second.Pools));
    Rain.Toggle();
    TestTrue(TEXT("interrupt without jumping"), FMath::IsNearlyEqual(Water.Drops, Second.Drops)
        && FMath::IsNearlyEqual(Water.Wet, Second.Wet));
    Rain.Advance(1.);
    TestTrue(TEXT("manual stop"), Water.Drops < Second.Drops && Water.Wet > 0.f);
    Rain.Toggle();
    Rain.Advance(45.);
    TestTrue(TEXT("manual rain persists"), Water.Drops == 1.f && Water.Pools == 1.f);
    Rain.Start(TEXT("AfterRain"));
    Rain.Advance(30.);
    TestTrue(TEXT("repeat the damp reference"), Water.Drops == 0.f && Water.Wet == .9f && Water.Pools == .9f);
    Rain.Start(TEXT("Dry"));
    TestTrue(TEXT("dry preset"), Water.Drops == 0.f && Water.Wet == 0.f && Water.Pools == 0.f);
    Rain.Start(TEXT("Rain"));
    TestTrue(TEXT("wet preset"), Water.Drops == 1.f && Water.Wet == 1.f && Water.Pools == 1.f);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FNorthGateCoverTest, "Voxilian.Runtime.NorthGateCover",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FNorthGateCoverTest::RunTest(const FString& Parameters)
{
    Voxilian::FNorthGateWorld World;
    FString Error;
    if (!World.Load(Error)) { AddError(Error); return false; }
    const Voxilian::FNorthGateCover Cover(World);
    TestEqual(TEXT("forecourt exposed"), Cover.At(0, -31).R, uint8(0));
    TestEqual(TEXT("west eave"), Cover.At(3, -36).R, uint8(5));
    TestEqual(TEXT("ridge over bench"), Cover.At(10, -31).R, uint8(7));
    TestEqual(TEXT("first step past the eave"), Cover.At(13, -31).R, uint8(0));
    TestEqual(TEXT("market canvas"), Cover.At(6, -7).R, uint8(4));
    TestEqual(TEXT("under the gate"), Cover.At(0, -21).R, uint8(6));
    TestTrue(TEXT("the small tree canopy leaks"), Cover.At(7, -54).G < 255 && Cover.At(7, -54).G > 0);
    TestEqual(TEXT("sky outside the world"), Cover.At(900, -20).R, uint8(0));
    return true;
}
#endif
