#pragma once

#include "CoreMinimal.h"

namespace Voxilian
{
// Server coordinates are metres, X east, -Z north, Y up. In Unreal the
// north-facing player looks down +X, with +Y to the right.
inline FVector ToUnreal(FVector P) { return FVector(-P.Z, P.X, P.Y) * 100.; }
inline FVector FromUnreal(FVector P) { return FVector(P.Y, P.Z, -P.X) / 100.; }

struct FBlock
{
    FIntVector Min, Max;
    int32 Material;
};

struct FItem
{
    FString Name, Material, Note;
    FIntVector Min = FIntVector::ZeroValue;
    FIntVector Max = FIntVector(1);
    int32 Radius = 0;
    int32 Rise = 0;
    bool IsPin() const { return Material.IsEmpty(); }
    bool operator==(const FItem& Other) const
    {
        // FString's == ignores case. Capitalization is part of the draft.
        return Name.Equals(Other.Name) && Material.Equals(Other.Material) && Note.Equals(Other.Note)
            && Min == Other.Min && Max == Other.Max && Radius == Other.Radius && Rise == Other.Rise;
    }
};

struct FMarker
{
    FString Name, Kind;
    FIntVector Position;
    int32 Radius = 0;
};

struct FRegion
{
    FString Name, Kind, Info;
    FIntVector Min, Max;
};

struct FAtlas
{
    FIntVector Min = FIntVector::ZeroValue;
    FIntVector Max = FIntVector::ZeroValue;
    TArray<FString> Materials;
    TArray<FBlock> Blocks;
    TArray<FMarker> Markers;
    TArray<FRegion> Regions;
    TArray<FItem> Items;

    static FString Serialize(const TArray<FItem>& Items);
    static bool Parse(const FString& Snapshot, FAtlas& Out);
};

// The JSON file is the only persistent gameplay document. The Unreal map
// owns art, lighting and Landscape edits. A rejected operation swaps neither.
class FAtlasDocument
{
public:
    FAtlas Atlas;
    FString Path, Status;
    bool bError = false;

    bool Open(const FString& File);
    bool Save(const FString& File);
    bool Apply(const TArray<FItem>& Items);
    bool Step(bool bRedo);
    bool Check(bool bExport);
    bool Walk(FIntPoint Start);
    TArray<FString> Backups() const;
    bool Restore(const FString& Backup, const FString& Destination);
    void ClearBackup();
    bool CanUndo() const { return !Undo.IsEmpty(); }
    bool CanRedo() const { return !Redo.IsEmpty(); }
    bool IsDirty() const { return !Saved.Equals(Current); }
    bool Ready() const { return !Current.IsEmpty(); }
    bool Fail(const FString& Message);
    static FString DraftDir();

private:
    FString Current, Saved, Disk, BackupPath;
    TArray<FString> Undo, Redo;

    bool Compile(const FString& Source, const TCHAR* Mode, FString& Output);
    bool Preview(const FString& Source);
    void BackupEdit();
    void Ok(const FString& Message);
};
}
