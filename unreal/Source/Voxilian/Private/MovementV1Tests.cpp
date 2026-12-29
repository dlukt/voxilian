#include "MovementV1.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "NorthGateWorld.h"
#include "Dom/JsonObject.h"
#include "Misc/AutomationTest.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "Serialization/JsonSerializer.h"

namespace Voxilian
{
IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWalkVectors, "Voxilian.Runtime.MovementV1",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWalkVectors::RunTest(const FString& Parameters)
{
    FNorthGateWorld World;
    FString Error, Text;
    if (!World.Load(Error))
    {
        AddError(Error);
        return false;
    }
    const FString Path = FPaths::ProjectDir() / TEXT("../testdata/world/north_gate_movement.json");
    TArray<TSharedPtr<FJsonValue>> Cases;
    if (!FFileHelper::LoadFileToString(Text, *Path) ||
        !FJsonSerializer::Deserialize(TJsonReaderFactory<>::Create(Text), Cases))
    {
        AddError(TEXT("Cannot read the shared movement fixture"));
        return false;
    }
    TestEqual(TEXT("shared cases"), Cases.Num(), 20);
    for (const auto& Value : Cases)
    {
        const auto& Row = Value->AsObject();
        if (!Row) { AddError(TEXT("Expected movement case")); return false; }
        const FString Name = Row->GetStringField(TEXT("name"));
        const auto& Start = Row->GetArrayField(TEXT("start"));
        const auto& End = Row->GetArrayField(TEXT("end"));
        const auto& Cell = Row->GetArrayField(TEXT("cell"));
        const int32 Ticks = Row->GetIntegerField(TEXT("ticks"));
        if (Start.Num() != 2 || End.Num() != 2 || Cell.Num() != 2 || Ticks <= 0 || Ticks > 1000)
        {
            AddError(Name + TEXT(" has invalid coordinates or duration"));
            return false;
        }
        FWalkInput Input;
        Input.Held = Row->GetIntegerField(TEXT("held"));
        Input.Yaw = Row->GetIntegerField(TEXT("yaw"));
        Input.bRun = Row->GetIntegerField(TEXT("run")) != 0;
        Input.bCanRun = Row->GetBoolField(TEXT("allow"));
        FWalkState State;
        State.Feet = FVector(Start[0]->AsNumber(), 0, Start[1]->AsNumber());
        for (int32 I = 0; I < Ticks; ++I)
        {
            if (!TestTrue(Name + TEXT(" valid input"), State.Step(World, Input))) { return false; }
        }
        TestEqual(Name + TEXT(" position"), State.Feet, FVector(End[0]->AsNumber(), 0, End[1]->AsNumber()), 1.e-9);
        TestEqual(Name + TEXT(" cell"), State.Cell(), FIntPoint(int32(Cell[0]->AsNumber()), int32(Cell[1]->AsNumber())));
        TestEqual(Name + TEXT(" speed"), int32(State.Speed), Row->GetIntegerField(TEXT("speed")));
        TestEqual(Name + TEXT(" blocked"), State.bBlocked, Row->GetBoolField(TEXT("blocked")));
        TestEqual(Name + TEXT(" facing"), State.Yaw, Input.Yaw);
    }
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWalkTiming, "Voxilian.Runtime.WalkTiming",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWalkTiming::RunTest(const FString& Parameters)
{
    FNorthGateWorld World;
    FString Error;
    if (!World.Load(Error))
    {
        AddError(Error);
        return false;
    }
    const FVector Start(.5, 0, -25.5);
    const auto North = FWalkInput::FromControls({0, 1}, 0, false);
    TestTrue(TEXT("W"), North.Held == FWalkInput::Forward);
    TestTrue(TEXT("A + S"), FWalkInput::FromControls({-1, -1}, 0, false).Held == (FWalkInput::Left | FWalkInput::Back));
    TestTrue(TEXT("D"), FWalkInput::FromControls({1, 0}, 0, false).Held == FWalkInput::Right);
    TestEqual(TEXT("negative degrees"), int32(FWalkInput::FromControls({}, -90, false).Yaw), 3072);
    TestEqual(TEXT("rounded turn wraps"), int32(FWalkInput::FromControls({}, 359.99, false).Yaw), 0);

    FWalkClock Clock;
    for (const int32 FPS : {30, 60, 100, 144})
    {
        Clock.Reset(Start);
        for (int32 Frame = 0; Frame < FPS; ++Frame) { Clock.Advance(World, North, 1.f / FPS); }
        TestEqual(FString::Printf(TEXT("one second at %d FPS"), FPS),
            Clock.Current().Feet, FVector(.5, 0, -29.), 1.e-9);
    }
    Clock.Reset(Start);
    Clock.Advance(World, North, .024);
    TestEqual(TEXT("no early step"), Clock.Current().Feet, Start);
    Clock.Advance(World, North, .051);
    TestEqual(TEXT("one fixed step"), Clock.Current().Feet, FVector(.5, 0, -25.675), 1.e-9);
    TestEqual(TEXT("halfway view"), Clock.ViewFeet(), FVector(.5, 0, -25.5875), 1.e-9);
    Clock.Reset(Start);
    TestEqual(TEXT("reset view"), Clock.ViewFeet(), Start);
    Clock.Advance(World, North, 4.);
    TestEqual(TEXT("bounded stall recovery"), Clock.Current().Feet, FVector(.5, 0, -26.375), 1.e-9);

    Clock.Reset({3.999, 0, -27.5});
    TestEqual(TEXT("avoid clipping into post"), Clock.ViewEye(World, 1.65), FVector(3.975, 1.65, -27.5), 1.e-9);
    TestEqual(TEXT("view does not move player"), Clock.Current().Feet.X, 3.999);
    Clock.Reset({3.999, 0, -30.5});
    TestEqual(TEXT("pass under beam"), Clock.ViewEye(World, 1.65), FVector(3.999, 1.65, -30.5), 1.e-9);
    Clock.Reset({3.999, 0, -28.001});
    TestEqual(TEXT("post corner"), Clock.ViewEye(World, 1.65), FVector(3.975, 1.65, -28.025), 1.e-9);

    FWalkState Elevated;
    Elevated.Feet = FVector(.5, .25, -25.5);
    Elevated.Step(World, North);
    TestEqual(TEXT("unchanged height"), Elevated.Feet.Y, .25);
    const FVector Before = Elevated.Feet;
    TestFalse(TEXT("invalid yaw"), Elevated.Step(World, {FWalkInput::Forward, 4096, true}));
    TestEqual(TEXT("rejection preserves position"), Elevated.Feet, Before);
    TestEqual(TEXT("rejection preserves yaw"), int32(Elevated.Yaw), 0);
    return true;
}
}
#endif
