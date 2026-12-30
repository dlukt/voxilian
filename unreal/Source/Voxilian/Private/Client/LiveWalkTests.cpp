#include "LiveWalk.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "ClientSession.h"
#include "Misc/AutomationTest.h"
#include "World/WorldV1.h"

namespace Voxilian::Client
{
namespace
{
FWorldState EmptyLane(int32 X = 10000)
{
    FWorldState World;
    World.Entities.Add(1, Wire::FEntity{1, 1, 0, {X, 0, 10000}, 0, 0});
    World.Cells.Add(FIntPoint(0, 0));
    World.Chunks.FindOrAdd(FIntPoint(0, 0)).Init(0, WorldV1::Volume);
    return World;
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FLiveControlsTest, "Voxilian.Runtime.Online.Movement.Controls",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FLiveControlsTest::RunTest(const FString& Parameters)
{
    auto World = EmptyLane();
    FLiveWalk Walk;
    Walk.Start(World, 2.);
    const FWalkInput Run{FWalkInput::Forward, 1024, true};
    TestFalse(TEXT("idle entry sends nothing"), Walk.Advance(World, {}, 2.05).IsSet());
    const auto First = Walk.Advance(World, Run, 2.1);
    TestTrue(TEXT("send run at first step"), First && First->InputSeq == 1 && First->Yaw == 1024
        && First->RunFlag == 1 && First->HeldDirs == 1 && Walk.Current().Speed == 70);
    TestFalse(TEXT("no 20 Hz send"), Walk.Advance(World, Run, 2.15).IsSet());
    TestTrue(TEXT("two predicted steps"), Walk.Current().Feet.Equals(FVector(10.7, 0, 10), 1.e-6));
    TestEqual(TEXT("server copy unchanged"), World.Entities[1].Pos, FIntVector(10000, 0, 10000));

    World.Stats.FindOrAdd(1).Add(3, Wire::FStatEntry{3, 9});
    const auto Low = Walk.Advance(World, Run, 2.2);
    TestTrue(TEXT("vigor gates prediction only"), Low && Low->RunFlag && Walk.Current().Speed == 35);
    World.Stats[1][3].Value = 10;
    Walk.Advance(World, Run, 2.25);
    TestEqual(TEXT("threshold permits running"), Walk.Current().Speed, uint8(70));
    const auto Stop = Walk.Advance(World, {0, 1024, true}, 2.3);
    TestTrue(TEXT("zero stop even with shift held"), Stop && !Stop->HeldDirs && !Stop->RunFlag && Stop->InputSeq == 3);
    TestFalse(TEXT("turn still rate limited"), Walk.Advance(World, {0, 4095}, 2.35).IsSet());
    const auto Turn = Walk.Advance(World, {0, 4095}, 2.4);
    TestTrue(TEXT("stationary turn"), Turn && Turn->Yaw == 4095 && !Turn->HeldDirs);
    const auto Before = Walk.Current().Feet;
    const auto Late = Walk.Advance(World, Run, 20.);
    TestTrue(TEXT("no burst or long catch-up"), Late && Late->InputSeq == 5
        && FVector::Dist(Before, Walk.Current().Feet) <= 1.751);
    TestFalse(TEXT("no second sample in the frame"), Walk.Advance(World, Run, 20.).IsSet());

    Walk.Start(World, 0.);
    Walk.Advance(World, Run, .05);
    Walk.Advance(World, {FWalkInput::Forward, 0, true}, .1);
    TestTrue(TEXT("hold sent heading until the turn goes on the wire"),
        Walk.Current().Feet.Equals(FVector(10.7, 0, 10), 1.e-6));
    Walk.Advance(World, {FWalkInput::Forward, 0, true}, .15);
    TestTrue(TEXT("predict the newly sampled heading"),
        Walk.Current().Feet.Equals(FVector(10.7, 0, 9.65), 1.e-6));

    World = EmptyLane(15800);
    Walk.Start(World, 0.);
    Walk.Advance(World, Run, .05);
    TestTrue(TEXT("second substep blocked by missing terrain"), Walk.Current().bBlocked
        && FMath::IsNearlyEqual(Walk.Current().Feet.X, 15.975, 1.e-5) && Walk.Current().Speed == 0);
    TestTrue(TEXT("keep the eye out of the wall"), Walk.Eye(World).X <= 15.97501);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FLiveRewindTest, "Voxilian.Runtime.Online.Movement.Rewind",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FLiveRewindTest::RunTest(const FString& Parameters)
{
    auto World = EmptyLane();
    FLiveWalk Walk;
    auto& Owner = World.Entities[1];
    const FWalkInput Run{FWalkInput::Forward, 1024, true};
    const FWalkInput North{FWalkInput::Forward, 0};

    // A turn at rest can be followed by many idle server ticks and then
    // one slow frame with three local steps. Only the first step has
    // run on the server when this reply arrives.
    Walk.Start(World, 0.);
    Walk.Advance(World, {0, 1024}, .05);
    World.LastInput = 1;
    Walk.Reconcile(World, 50);
    Walk.Advance(World, Run, .20);
    World.LastInput = 2;
    Owner.Pos.X = 10350;
    Walk.Reconcile(World, 60);
    TestTrue(TEXT("idle time does not advance a fresh run"), !Walk.Corrections()
        && Walk.Current().Feet.Equals(FVector(11.05, 0, 10), 1.e-6));

    // Uneven packet delivery changes the acknowledged sequence without
    // changing the held direction. Three steps per packet locally.
    for (const int32 Late : {0, 2})
    {
        auto Lane = EmptyLane(1000);
        Walk.Start(Lane, 0.);
        for (int32 I = 1; I <= 5; ++I) { Walk.Advance(Lane, Run, I * .15); }
        for (int32 I = 0; I <= 4; ++I)
        {
            Lane.LastInput = FMath::Max(1, I + 1 - Late);
            Lane.Entities[1].Pos.X = 1350 + 700 * I;
            Walk.Reconcile(Lane, 100 + 2 * I);
        }
        TestTrue(TEXT("steady run through early or late acknowledgements"), !Walk.Corrections()
            && Walk.Current().Feet.Equals(FVector(6.25, 0, 10), 1.e-6));
        // A genuine denial must still rewind to 4.15 m. Only the 3 * Late
        // samples *after* the acknowledged sequence can be reapplied.
        Walk.Reconcile(Lane, 110);
        TestTrue(TEXT("denied steps still count"), Walk.Corrections() == 1
            && Walk.Current().Feet.Equals(FVector(4.15 + 1.05 * Late, 0, 10), 1.e-6));
    }

    Owner.Pos.X = 10000;
    World.LastInput = MAX_uint32 - 1;
    Walk.Start(World, 0.);
    Walk.Advance(World, Run, .05);
    Walk.Advance(World, Run, .10);
    Walk.Advance(World, North, .15);
    Walk.Advance(World, North, .20);
    TestEqual(TEXT("independent input counter wraps"), Walk.InputSeq(), uint32(0));
    World.LastInput = MAX_uint32;
    Owner.Pos.X = 10350;
    Walk.Reconcile(World, MAX_uint32);
    TestEqual(TEXT("delayed first reply compares to old step"), Walk.Corrections(), uint32(0));
    Owner.Pos.X = 10350;
    Walk.Reconcile(World, 1);
    TestEqual(TEXT("same held run now denied across tick wrap"), Walk.Corrections(), uint32(1));
    TestTrue(TEXT("only newer north steps replayed"), Walk.Current().Feet.Equals(FVector(10.35, 0, 9.65), 1.e-6));
    World.LastInput = 0;
    Owner.Pos.Z = 9650;
    Walk.Reconcile(World, 2);
    TestEqual(TEXT("replay updates stored samples"), Walk.Corrections(), uint32(1));

    World = EmptyLane();
    Walk.Start(World, 0.);
    Walk.Advance(World, North, .05);
    Walk.Advance(World, North, .10);
    Walk.Advance(World, North, .15);
    World.LastInput = 2;
    World.Entities[1].Pos.Z = 9975;
    Walk.Reconcile(World, 11);
    TestTrue(TEXT("coalesced reply at exactly 50 cm"), Walk.Corrections() == 0
        && FMath::IsNearlyEqual(Walk.Current().Feet.Z, 9.475, 1.e-6));
    Walk.Advance(World, North, .2);
    World.Entities[1].Pos.Z = 9801;
    Walk.Reconcile(World, 12);
    TestEqual(TEXT("501 mm requires reconciliation"), Walk.Corrections(), uint32(1));
    Walk.Advance(World, {}, .25);
    World.LastInput = 3;
    World.Entities[1].Pos.Z = 9750;
    Walk.Reconcile(World, 13);
    TestTrue(TEXT("stop settles small residual without counting a correction"), Walk.Corrections() == 1
        && Walk.Current().Feet.Equals(FVector(10, 0, 9.75), 1.e-6));

    World = EmptyLane();
    Walk.Start(World, 0.);
    for (int32 I = 1; I <= 120; ++I) { Walk.Advance(World, Run, .05 * I); }
    World.LastInput = 1;
    Walk.Reconcile(World, 120);
    TestTrue(TEXT("expired history resyncs without inventing steps"), Walk.Corrections() == 1
        && Walk.Current().Feet.Equals(FVector(10, 0, 10), 1.e-6));
    World.Entities[1].Pos.X = -84800;
    Walk.Reconcile(World, 121);
    TestTrue(TEXT("large correction alone does not imply a portal"), Walk.Corrections() == 2 && Walk.Portals() == 0);
    World.Entities[1].Pos = {-224000, 0, 0};
    Walk.Reconcile(World, 122);
    TestEqual(TEXT("wrong approach is still a correction"), Walk.Corrections(), uint32(3));

    World.Entities[1].Pos = {-84800, 0, 0};
    Walk.Start(World, 0.);
    World.Entities[1].Pos = {-224000, 0, 0};
    Walk.Snapshot(World);
    Walk.Reconcile(World, 123);
    TestTrue(TEXT("landing snapshot and movement count one transfer"), Walk.Portals() == 1 && Walk.Corrections() == 0
        && Walk.Eye(World).Equals(FVector(-224, 1.65, 0)));
    World.Entities[1].Pos = {-215900, 0, 0};
    Walk.Reconcile(World, 168);
    World.Entities[1].Pos = {-80000, 0, 0};
    Walk.Reconcile(World, 170);
    TestTrue(TEXT("coalesced return transfer"), Walk.Portals() == 2 && Walk.Corrections() == 1);
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FLiveStopTest, "Voxilian.Runtime.Online.Movement.Release",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FLiveStopTest::RunTest(const FString& Parameters)
{
    auto World = EmptyLane();
    FLiveWalk Walk;
    Walk.Start(World, 0.);
    const FWalkInput Idle{0, 1024};
    Walk.Advance(World, Idle, .05);
    World.LastInput = 1;
    Walk.Reconcile(World, 100);
    // A very short tap between two possible sends must not strand the
    // camera one predicted step away from a stationary server.
    Walk.Advance(World, {FWalkInput::Forward, 1024}, .10);
    const auto Settle = Walk.Advance(World, Idle, .15);
    TestTrue(TEXT("request an authoritative rest"), Settle && !Settle->HeldDirs);
    World.LastInput = Walk.InputSeq();
    Walk.Reconcile(World, 102);
    TestTrue(TEXT("settled without a correction"), !Walk.Corrections()
        && Walk.Current().Feet.Equals(FVector(10, 0, 10), 1.e-6));

    Walk.Advance(World, {FWalkInput::Forward, 1024}, .25);
    const auto Stop = Walk.Advance(World, Idle, .35);
    TestTrue(TEXT("initial release"), Stop && !Stop->HeldDirs);
    TestFalse(TEXT("do not flood idle updates"), Walk.Advance(World, Idle, .55).IsSet());
    const auto Retry = Walk.Advance(World, Idle, 1.4);
    TestTrue(TEXT("repeat unconfirmed stop with a fresh sequence"), Retry && Stop
        && Retry->InputSeq == Stop->InputSeq + 1 && !Retry->HeldDirs);
    World.LastInput = Walk.InputSeq();
    Walk.Reconcile(World, 127);
    TestFalse(TEXT("no idle sends after confirmation"), Walk.Advance(World, Idle, 4.).IsSet());
    return true;
}
}
#endif
