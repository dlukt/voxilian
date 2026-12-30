#include "NorthGateWorld.h"

#include "Dom/JsonObject.h"
#include "HAL/FileManager.h"
#include "Misc/ConfigCacheIni.h"
#include "Misc/FileHelper.h"
#include "Misc/Paths.h"
#include "Misc/SecureHash.h"
#include "Serialization/JsonSerializer.h"

namespace Voxilian
{
namespace
{
// Freeze the vocabulary and extent of the v1 atlas. A new arrangement
// requires an explicit runtime upgrade, even if a snapshot was re-pinned.
const FIntVector Lower(-576, -1, -256);
const FIntVector Upper(576, 15, 256);
const int32 Width = Upper.X - Lower.X;
const int32 Plane = Width * (Upper.Z - Lower.Z);
constexpr const TCHAR* MaterialNames[] = {
    TEXT("air"), TEXT("grass"), TEXT("sand"), TEXT("soil"), TEXT("stone"), TEXT("slate"),
    TEXT("brick"), TEXT("cobble"), TEXT("water"), TEXT("planks"), TEXT("timber"), TEXT("leaves"),
    TEXT("reed"), TEXT("canvas"), TEXT("terracotta"), TEXT("copper"), TEXT("glass"), TEXT("snow"),
    TEXT("ice"), TEXT("basalt"), TEXT("ash"), TEXT("ember"), TEXT("obsidian"), TEXT("crystal"), TEXT("portal"),
    TEXT("limestone"), TEXT("moss"), TEXT("iron"), TEXT("cloth"), TEXT("clay"), TEXT("gravel"), TEXT("shingle")
};
static_assert(UE_ARRAY_COUNT(MaterialNames) == 32);

int32 Offset(int32 X, int32 Y, int32 Z)
{
    return (X - Lower.X) + (Z - Lower.Z) * Width + (Y - Lower.Y) * Plane;
}

bool ReadFile(const FString& Path, int64 Limit, TArray<uint8>& Bytes)
{
    TUniquePtr<FArchive> File(IFileManager::Get().CreateFileReader(*Path));
    if (!File || File->TotalSize() <= 0 || File->TotalSize() > Limit) { return false; }
    Bytes.SetNumUninitialized(int32(File->TotalSize()));
    File->Serialize(Bytes.GetData(), Bytes.Num());
    return File->Close() && !File->IsError();
}

FString ContentHash(const TArray<uint8>& Bytes)
{
    return FSHA1::HashBuffer(Bytes.GetData(), Bytes.Num()).ToString().ToLower();
}

using FValues = TArray<TSharedPtr<FJsonValue>>;

bool Integer(const TSharedPtr<FJsonValue>& Value, int32& Out)
{
    return Value->Type == EJson::Number && Value->TryGetNumber(Out) && Value->AsNumber() == Out;
}

bool Point(const FValues& Row, int32 At, FIntVector& Out)
{
    return Integer(Row[At], Out.X) && Integer(Row[At+1], Out.Y) && Integer(Row[At+2], Out.Z);
}

#if WITH_EDITOR
bool MatchesAtlas(const FJsonObject& Root)
{
    const TSharedPtr<FJsonObject>* Files;
    if (!Root.TryGetObjectField(TEXT("world_files"), Files) ||
        !(*Files)->HasField(TEXT("world.toml")) || !(*Files)->HasField(TEXT("seed/world/atlas.toml")))
    {
        return false;
    }
    const FString Backend = FPaths::ProjectDir() / TEXT("../backend/voxilian");
    TArray<uint8> Bytes;
    for (const auto& Entry : (*Files)->Values)
    {
        const FString File(Entry.Key);
        const bool bLayer = FPaths::GetPath(File).Equals(TEXT("seed/world")) && File.EndsWith(TEXT(".toml"));
        FString Hash;
        if ((!bLayer && !File.Equals(TEXT("world.toml"))) || !Entry.Value->TryGetString(Hash)
            || !ReadFile(Backend / File, 1024 * 1024, Bytes) || !ContentHash(Bytes).Equals(Hash))
        {
            return false;
        }
    }
    return true;
}
#endif
}

bool FNorthGateWorld::Load(FString& Error)
{
    *this = {};
    Error.Reset();
    FString Expected;
    const FString Path = FPaths::ProjectContentDir() / TEXT("WorldData/NorthGate.vxw");
    GConfig->GetString(TEXT("Voxilian.NorthGate"), TEXT("SnapshotHash"), Expected, GGameIni);
    FString DraftHash;
#if WITH_EDITOR
    // Detect edits made after export without asking a packaged game for
    // repository files. A standalone package carries its own revision pin.
    TArray<uint8> Source;
    if (!ReadFile(FPaths::ProjectDir() / TEXT("../worldbuilding/north_gate.json"), 1024 * 1024, Source))
    {
        Error = TEXT("Cannot verify worldbuilding/north_gate.json.");
        return false;
    }
    DraftHash = ContentHash(Source);
#endif
    return LoadSnapshot(Path, Expected, DraftHash, Error);
}

bool FNorthGateWorld::LoadSnapshot(const FString& Path, const FString& Expected, const FString& DraftHash, FString& Error)
{
    TArray<uint8> Bytes;
    if (!ReadFile(Path, 4 * 1024 * 1024, Bytes))
    {
        Error = TEXT("Cannot read the North Gate snapshot. Run bash tools/world_editor.sh runtime or reinstall the build.");
        return false;
    }
    if (!Expected.Equals(ContentHash(Bytes)))
    {
        Error = TEXT("North Gate snapshot is missing its revision, stale or damaged.");
        return false;
    }
    FString Text;
    FFileHelper::BufferToString(Text, Bytes.GetData(), Bytes.Num());
    if (!Decode(Text, DraftHash, Error)) { return false; }
    Revision = Expected;
    return true;
}

bool FNorthGateWorld::Decode(const FString& Text, const FString& DraftHash, FString& Error)
{
    TSharedPtr<FJsonObject> Root;
    const FValues *Min, *Max, *Materials, *Rows;
    FIntVector Lo, Hi;
    FString Mode, Name, Hash;
    if (!FJsonSerializer::Deserialize(TJsonReaderFactory<>::Create(Text), Root) || !Root)
    {
        Error = TEXT("Malformed North Gate JSON.");
        return false;
    }
    if (!Root->HasTypedField<EJson::Number>(TEXT("format")) || Root->GetNumberField(TEXT("format")) != 1
        || !Root->HasTypedField<EJson::Number>(TEXT("world_version")) || Root->GetNumberField(TEXT("world_version")) != 1
        || !Root->TryGetStringField(TEXT("mode"), Mode) || !Mode.Equals(TEXT("classic")))
    {
        Error = TEXT("Expected North Gate format 1, classic world v1.");
        return false;
    }
    if (!Root->TryGetStringField(TEXT("draft"), Name) || !Name.Equals(TEXT("north_gate.json"))
        || !Root->TryGetStringField(TEXT("draft_hash"), Hash) || Hash.Len() != FSHAHash::GetStringLen())
    {
        Error = TEXT("Missing or incompatible North Gate draft identity.");
        return false;
    }
    for (TCHAR Digit : Hash)
    {
        if (!FChar::IsHexDigit(Digit))
        {
            Error = TEXT("Malformed North Gate draft hash.");
            return false;
        }
    }
    if (!DraftHash.IsEmpty() && !Hash.Equals(DraftHash))
    {
        Error = TEXT("North Gate draft changed after export. Check the draft and rebuild the snapshot.");
        return false;
    }
#if WITH_EDITOR
    if (!MatchesAtlas(*Root))
    {
        Error = TEXT("Base world files are missing or changed after the North Gate export.");
        return false;
    }
#endif
    if (!Root->TryGetArrayField(TEXT("min"), Min) || Min->Num() != 3 || !Point(*Min, 0, Lo) || Lo != Lower
        || !Root->TryGetArrayField(TEXT("max"), Max) || Max->Num() != 3 || !Point(*Max, 0, Hi) || Hi != Upper)
    {
        Error = TEXT("Unexpected North Gate world bounds.");
        return false;
    }
    if (!Root->TryGetArrayField(TEXT("materials"), Materials) || Materials->Num() != UE_ARRAY_COUNT(MaterialNames))
    {
        Error = TEXT("Expected all 32 world v1 materials.");
        return false;
    }
    for (int32 Id = 0; Id < Materials->Num(); ++Id)
    {
        FString Material;
        if (!(*Materials)[Id]->TryGetString(Material) || !Material.Equals(MaterialNames[Id]))
        {
            Error = FString::Printf(TEXT("Incompatible North Gate material ID %d."), Id);
            return false;
        }
    }
    if (!Root->TryGetArrayField(TEXT("boxes"), Rows) || Rows->IsEmpty())
    {
        Error = TEXT("Missing North Gate geometry.");
        return false;
    }
    FNorthGateWorld Next;
    Next.Voxels.SetNumZeroed(Plane * (Upper.Y - Lower.Y));
    Next.Boxes.Reserve(Rows->Num());
    for (const auto& Value : *Rows)
    {
        const FValues* Row;
        int32 Id;
        if (!Value->TryGetArray(Row) || Row->Num() != 7 || !Integer((*Row)[0], Id)
            || Id <= 0 || !Materials->IsValidIndex(Id) || !Point(*Row, 1, Lo) || !Point(*Row, 4, Hi)
            || Lo.X < Lower.X || Lo.Y < Lower.Y || Lo.Z < Lower.Z
            || Hi.X > Upper.X || Hi.Y > Upper.Y || Hi.Z > Upper.Z
            || Lo.X >= Hi.X || Lo.Y >= Hi.Y || Lo.Z >= Hi.Z)
        {
            Error = FString::Printf(TEXT("Invalid North Gate box %d."), Next.Boxes.Num());
            return false;
        }
        Next.Boxes.Add({Lo, Hi, uint8(Id)});
        for (int32 Y = Lo.Y; Y < Hi.Y; ++Y)
        {
            for (int32 Z = Lo.Z; Z < Hi.Z; ++Z)
            {
                for (int32 X = Lo.X; X < Hi.X; ++X)
                {
                    uint8& Cell = Next.Voxels[Offset(X, Y, Z)];
                    if (Cell != 0)
                    {
                        Error = TEXT("Overlapping North Gate boxes.");
                        return false;
                    }
                    Cell = uint8(Id);
                }
            }
        }
    }
    if (MakeArrayView(Next.Voxels.GetData(), Plane).Contains(uint8(0)))
    {
        Error = TEXT("Incomplete North Gate floor.");
        return false;
    }
    *this = MoveTemp(Next);
    return true;
}

int32 FNorthGateWorld::MaterialAt(FIntVector Voxel) const
{
    if (Voxels.IsEmpty() || Voxel.X < Lower.X || Voxel.Y < Lower.Y || Voxel.Z < Lower.Z
        || Voxel.X >= Upper.X || Voxel.Y >= Upper.Y || Voxel.Z >= Upper.Z)
    {
        return INDEX_NONE;
    }
    return Voxels[Offset(Voxel.X, Voxel.Y, Voxel.Z)];
}
}
