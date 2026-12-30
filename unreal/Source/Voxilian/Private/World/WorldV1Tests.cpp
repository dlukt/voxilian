#include "WorldV1.h"

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
#include "FixtureBytes.h"
#include "Misc/AutomationTest.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "Misc/ConfigCacheIni.h"
#include "Serialization/JsonSerializer.h"
#include <limits>

namespace Voxilian::WorldV1
{
namespace
{
FString WorldFixture(const TCHAR* File)
{
    return FPaths::ProjectDir() / TEXT("../testdata/world") / File;
}

// The flat fixture tables use INI-compatible sections with JSON integer
// tuples. Read them directly so a changed vector is visible to the editor.
template <typename T, int32 N>
bool Tuple(const FConfigFile& Doc, const TCHAR* Key, const TCHAR* Field, T (&Out)[N])
{
    FString Raw;
    TArray<TSharedPtr<FJsonValue>> Values;
    if (!Doc.GetString(Key, Field, Raw)
        || !FJsonSerializer::Deserialize(TJsonReaderFactory<>::Create(Raw), Values)
        || Values.Num() != N) { return false; }
    for (int32 I = 0; I < N; ++I)
    {
        if (Values[I]->Type != EJson::Number || !Values[I]->TryGetNumber(Out[I])
            || Values[I]->AsNumber() != double(Out[I])) { return false; }
    }
    return true;
}
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWorldClassicTest, "Voxilian.Runtime.WorldV1.Classic",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWorldClassicTest::RunTest(const FString& Parameters)
{
    TArray<uint8> Hex;
    if (!FFileHelper::LoadFileToArray(Hex, *WorldFixture(TEXT("chunk_v1.hex")))) { return false; }
    const auto Chunk = DecodeChunk(DecodeFixtureHex(Hex));
    if (!TestEqual(TEXT("full classic chunk"), Chunk.Num(), Volume)) { return false; }
    for (int32 I = 0; I < Volume; ++I)
    {
        const uint8 Want = I < 256 ? 1 : I == 259 || I == 260 ? 9 : I == 511 ? 10 : 0;
        if (Chunk[I] != Want)
        {
            AddError(FString::Printf(TEXT("Unexpected material at offset %d"), I));
            return false;
        }
    }

    const TArray<TArray<uint8>> Invalid = {
        {}, {1}, {2,0,16,1}, {1,0,16}, {1,0,16,1,1}, {1,0,0,0,0,16,1},
        {1,0,16,32}, {1,0,8,1,0,8,1}, {1,255,15,0}, {1,1,16,1}, {1,0,16,1,1,0,0},
    };
    for (const auto& Bytes : Invalid)
    {
        TestTrue(TEXT("reject malformed or noncanonical runs"), DecodeChunk(Bytes).IsEmpty());
    }
    TArray<uint8> MaxRuns = {1};
    for (int32 I = 0; I < Volume; ++I) { MaxRuns.Append({1, 0, uint8(30 + I % 2)}); }
    TestEqual(TEXT("4096 alternating runs"), DecodeChunk(MaxRuns).Num(), Volume);
    MaxRuns.Append({1, 0, 0});
    TestTrue(TEXT("too many runs"), DecodeChunk(MaxRuns).IsEmpty());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWorldAddressTest, "Voxilian.Runtime.WorldV1.Address",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWorldAddressTest::RunTest(const FString& Parameters)
{
    const auto Origin = ChunkOrigin({-2, 3}, 3);
    TestTrue(TEXT("signed chunk origin"), Origin && *Origin == FInt64Vector(-48, -1, 112));
    const auto Plank = Locate({-45, 0, 112});
    TestTrue(TEXT("classic plank"), Plank && Plank->Cell == FIntPoint(-2, 3) && Plank->Index == 3 && Plank->Offset == 259);
    const auto Extreme = ChunkOrigin({MIN_int32, MAX_int32}, 3);
    TestTrue(TEXT("no 32-bit wrap"), Extreme && Extreme->X == -68719476720LL && Extreme->Z == 68719476720LL);
    TestFalse(TEXT("invalid chunk"), ChunkOrigin({0, 0}, 4).IsSet());
    TestFalse(TEXT("below world"), Locate({0, MIN_int32, 0}).IsSet());
    TestFalse(TEXT("above world"), Locate({0, 15, 0}).IsSet());
    const auto Boundary = Locate({-0.001, 14.999, -16.001});
    TestTrue(TEXT("floor before splitting"), Boundary && Boundary->Cell == FIntPoint(-1, -1)
        && Boundary->Index == 1 && Boundary->Offset == 4095);
    TestFalse(TEXT("outside signed cells"), Locate({68719476736., 0, 0}).IsSet());
    const auto First = Locate({-68719476736., -1, 0});
    TestTrue(TEXT("first signed cell"), First && First->Cell.X == MIN_int32 && First->Index == 0);
    for (int32 X : {MIN_int32, -33, -32, -17, -16, -1, 0, 15, 16, 31, 32, MAX_int32})
    {
        for (int32 Z : {-33, -32, -1, 0, 16, 32})
        {
            const auto A = Locate(FVector(X, 14, Z));
            if (!A || A->Offset < 3840 || A->Offset >= Volume) { return false; }
            const auto Base = ChunkOrigin(A->Cell, A->Index);
            if (!Base || Base->X + A->Offset % 16 != X || Base->Z + (A->Offset / 16) % 16 != Z) { return false; }
        }
    }
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWorldPortalTest, "Voxilian.Runtime.WorldV1.Portals",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWorldPortalTest::RunTest(const FString& Parameters)
{
    FConfigFile Doc;
    Doc.Read(WorldFixture(TEXT("portal.toml")));
    if (!TestEqual(TEXT("both test gates"), Doc.Num(), 2)) { return false; }
    for (const TCHAR* Key : {TEXT("portal.west_gate"), TEXT("portal.east_gate")})
    {
        int32 Low[3], High[3], Target[3];
        if (!Tuple(Doc, Key, TEXT("min"), Low) || !Tuple(Doc, Key, TEXT("max"), High)
            || !Tuple(Doc, Key, TEXT("destination"), Target)) { return false; }
        const FPortal Portal{{Low[0], Low[1], Low[2]}, {High[0], High[1], High[2]}, {Target[0], Target[1], Target[2]}};
        const bool West = FCString::Strcmp(Key, TEXT("portal.west_gate")) == 0;
        TestTrue(TEXT("destination"), Portal.Destination == (West ? FIntVector(-306, 0, 7) : FIntVector(-15, 0, -2)));
        TestTrue(TEXT("inclusive minimum"), Portal.Contains(FVector(Portal.Min)));
        TestTrue(TEXT("just inside"), Portal.Contains(FVector(Portal.Max) - FVector(0.001)));
        for (int32 Axis = 0; Axis < 3; ++Axis)
        {
            FVector P(Portal.Min);
            P[Axis] -= 0.001;
            TestFalse(TEXT("below minimum"), Portal.Contains(P));
            P[Axis] = Portal.Max[Axis];
            TestFalse(TEXT("exclusive maximum"), Portal.Contains(P));
            P[Axis] = std::numeric_limits<double>::quiet_NaN();
            TestFalse(TEXT("invalid point"), Portal.Contains(P));
        }
    }
    // Real atlas gates differ from the small geometry example.
    TestTrue(TEXT("west road"), PortalAt({-88, 0, -2}) == FIntVector(-224, 0, 0));
    TestTrue(TEXT("vault exit"), PortalAt({-214, 0, 0}) == FIntVector(-80, 0, 0));
    TestTrue(TEXT("leave hold"), PortalAt({510, 0, -18}) == FIntVector::ZeroValue);
    TestFalse(TEXT("outside road"), PortalAt({-85, 0, 0}).IsSet());
    TestFalse(TEXT("no fixture gate in published atlas"), PortalAt({-19, 0, -4}).IsSet());
    return true;
}

IMPLEMENT_SIMPLE_AUTOMATION_TEST(FWorldProceduralTest, "Voxilian.Runtime.WorldV1.Procedural",
    EAutomationTestFlags::EditorContext | EAutomationTestFlags::ProductFilter)

bool FWorldProceduralTest::RunTest(const FString& Parameters)
{
    FConfigFile Doc;
    Doc.Read(WorldFixture(TEXT("procedural.toml")));
    if (!TestEqual(TEXT("shared vector count"), Doc.Num(), 88)) { return false; }
    constexpr uint64 Seeds[] = {0, 1ull << 63, 0xdeadbeef01020304ull, MAX_uint64};
    uint64 Changed = 0;
    for (int32 Group = 0; Group < 4; ++Group)
    {
        for (int32 Row = 0; Row < 22; ++Row)
        {
            const FString Key = FString::Printf(TEXT("vector.s%d_%02d"), Group, Row);
            uint32 Words[2];
            int32 Address[3];
            FString Hex;
            if (!Tuple(Doc, *Key, TEXT("seed"), Words) || !Tuple(Doc, *Key, TEXT("chunk"), Address)
                || !Doc.GetString(*Key, TEXT("bytes"), Hex)) { AddError(Key); return false; }
            const uint64 Seed = (uint64(Words[1]) << 32) | Words[0];
            if (!TestEqual(*Key, Seed, Seeds[Group])) { return false; }
            const auto Ascii = StringCast<UTF8CHAR>(*Hex, Hex.Len());
            const auto Bytes = DecodeFixtureHex({reinterpret_cast<const uint8*>(Ascii.Get()), Ascii.Length()});
            const auto Expected = DecodeChunk(Bytes);
            const auto Actual = GenerateChunk({Address[0], Address[1]}, Address[2], Seed);
            if (!TestEqual(*Key, Expected.Num(), Volume) || !TestEqual(*Key, Actual.Num(), Volume)) { return false; }
            if (Seed == 0)
            {
                for (uint32 Bit = 0; Bit < 64; ++Bit)
                {
                    const uint64 Mask = 1ull << Bit;
                    if ((Changed & Mask) == 0)
                    {
                        const auto Single = GenerateChunk({Address[0], Address[1]}, Address[2], Mask);
                        if (!TestEqual(*Key, Single.Num(), Volume)) { return false; }
                        if (Single != Expected) { Changed |= Mask; }
                    }
                }
            }
            for (int32 I = 0; I < Volume; ++I)
            {
                if (Actual[I] != Expected[I])
                {
                    AddError(FString::Printf(TEXT("%s offset %d: generated %d, expected %d"), *Key, I, Actual[I], Expected[I]));
                    return false;
                }
            }
        }
    }
    TestEqual(TEXT("each seed bit changes terrain"), Changed, uint64(MAX_uint64));
    for (const FIntPoint& Cell : {FIntPoint(-19, 0), FIntPoint(18, 0), FIntPoint(0, 8), FIntPoint(0, -9),
        FIntPoint(MIN_int32, MAX_int32)})
    {
        const auto ExteriorChunk = GenerateChunk(Cell, 0, MAX_uint64);
        TestTrue(TEXT("solid atlas exterior"), ExteriorChunk.Num() == Volume
            && !ExteriorChunk.ContainsByPredicate([](uint8 M) { return M != 4; }));
    }
    TestTrue(TEXT("invalid index"), GenerateChunk({0, 0}, 4, 0).IsEmpty());
    TestEqual(TEXT("first corner"), GenerateChunk({-18, -8}, 0, 0).Num(), Volume);
    TestEqual(TEXT("last corner"), GenerateChunk({17, 7}, 3, 0).Num(), Volume);
    return true;
}
}
#endif
