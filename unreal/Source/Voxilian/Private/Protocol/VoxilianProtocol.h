#pragma once

#include "CoreMinimal.h"
#include "Misc/TVariant.h"

namespace Voxilian::Wire
{
// One WebSocket binary message, including the 12-byte header.
inline constexpr int32 MaxFrameSize = 65536;
enum class EDirection : uint8 { ClientToServer, ServerToClient };
enum class EOp : uint16
{
    Hello = 100, Reauth = 101, Move = 102, Attack = 103, Cast = 104, Use = 105,
    Get = 106, Drop = 107, Put = 108, Give = 109, Offer = 110, Counter = 111,
    Accept = 112, Cancel = 113, Buy = 114, Rest = 115, Eat = 116, Say = 117,
    SayGroup = 118, SafetyToggle = 119, RespawnAck = 120, CharacterList = 121,
    CharacterCreate = 122, CharacterDelete = 123, EnterWorld = 124, Ack = 125,
    LeaveWorld = 126, AdminCommand = 127,

    Welcome = 200, ReauthOK = 201, Error = 202, CellSnapshot = 203, EntityCreate = 204,
    EntityMove = 205, EntityRemove = 206, Stat = 207, StatGroup = 208, Said = 209,
    Effect = 210, InventoryDelta = 211, OfferUpdate = 212, TradeResult = 213,
    Death = 214, Respawn = 215, CharacterListResult = 216, CharacterOp = 217,
    ChunkFragment = 218, WorldReady = 219, ShopList = 220, AdminResult = 221
};

// Keep unsigned handles, signed millimetres and raw flags intact. Interpret
// session-local handles only within the session that introduced them.
struct FEmpty {};
struct FHello { uint32 ClientVersion; uint16 ProtoVersion; FString AccessToken; };
struct FReauth { FString AccessToken; };
struct FMove { uint32 InputSeq; uint8 HeldDirs, RunFlag; uint16 Yaw; };
struct FAttack { uint32 Target; };
struct FCast { uint16 Spell; uint32 Target; };
struct FUse { uint8 Kind; uint32 Id; };
struct FGet { uint32 Entity, Item; };
struct FItemRef { uint32 Item; };
struct FPut { uint32 Item, Container; };
struct FGive { uint32 Target, Item; uint16 Qty; };
struct FOffer { uint32 Target; TArray<uint32> Items; };
struct FCounter { TArray<uint32> Items; };
struct FBuy { uint32 Vendor; uint16 Listing, Qty; };
struct FRest { uint8 State; };
struct FSay { uint8 Channel; FString Text; };
struct FSayGroup { FString Text; };
struct FCharacterCreate
{
    uint8 Slot;
    FString Name;
    uint8 Gender, HairStyle, HairColor, SkinTone;
    uint8 Parts[5], Stats[6];
    TArray<uint16> Spells, Skills;
};
struct FSlot { uint8 Slot; };
struct FAck { uint32 AckSeq; };
struct FAdminCommand { TArray<FString> Args; };

struct FWelcome
{
    uint64 ServerTimeMs;
    uint8 Chunk;
    uint16 AoiRadius;
    TArray<uint16> TickRates;
    uint8 Mode;
    uint64 Seed;
    uint32 WorldVersion;
};
struct FError { uint16 Code; FString Message; };
struct FEntity
{
    uint32 Entity;
    uint8 Kind;
    uint16 Proto;
    FIntVector Pos;
    uint16 Angle;
    uint8 Speed;
};
struct FCellSnapshot { FIntPoint Cell; TArray<FEntity> Entities; };
struct FEntityMove
{
    uint32 Entity;
    FIntVector Pos;
    uint16 Angle;
    uint8 Speed;
    uint32 LastInput;
};
struct FEntityRemove { uint32 Entity; };
struct FStatEntry { uint8 StatId; int32 Value, Min, Max, CurMax; };
struct FStat { uint32 Entity; FStatEntry Entry; };
struct FStatGroup { uint32 Entity; TArray<FStatEntry> Stats; };
struct FSaid { uint32 From; uint8 Channel; FString Text; };
struct FEffect { uint16 Id; uint32 Target; FIntVector Pos; };
struct FInventoryEntry
{
    uint32 Item;
    uint16 Proto, Qty;
    int32 Hits;
    uint8 Location;
    uint32 Container;
    FString Slot;
};
struct FInventoryDelta { TArray<FInventoryEntry> Items; };
struct FOfferItem { uint32 Item; uint16 Qty; };
struct FOfferUpdate { uint32 With; uint8 State; TArray<FOfferItem> Items; };
struct FTradeResult { uint8 Ok; };
struct FDeath { uint32 Victim; };
struct FRespawn { FIntVector Pos; };
struct FCharacterSummary { uint8 Slot; FString Name; uint16 Level; };
struct FCharacterListResult { TArray<FCharacterSummary> Characters; };
struct FCharacterOp { uint8 Operation, Ok; };
struct FChunkFragment
{
    FIntPoint Cell;
    uint32 Chunk;
    uint16 Fragment, Count;
    TArray<uint8> Bytes;
};
struct FShopListing { uint16 Listing; uint32 Price; uint16 Qty; };
struct FShopList { uint32 Vendor; TArray<FShopListing> Listings; };
struct FAdminResult { uint32 RequestSeq; uint8 Status; };

struct FMessage
{
    EOp Op;
    uint16 Version;
    uint32 Seq, Tick;
    TVariant<FEmpty, FHello, FReauth, FMove, FAttack, FCast, FUse, FGet, FItemRef, FPut, FGive,
        FOffer, FCounter, FBuy, FRest, FSay, FSayGroup, FCharacterCreate, FSlot, FAck, FAdminCommand,
        FWelcome, FError, FCellSnapshot, FEntity, FEntityMove, FEntityRemove, FStat, FStatGroup, FSaid,
        FEffect, FInventoryDelta, FOfferUpdate, FTradeResult, FDeath, FRespawn, FCharacterListResult,
        FCharacterOp, FChunkFragment, FShopList, FAdminResult> Payload;
};

// Runtime versions start at 1. Accept additive suffixes within protocol v1.
// Failure produces no message and never changes the active world.
TOptional<FMessage> DecodeFrame(TConstArrayView<uint8> Bytes, EDirection Direction);

// Empty on unknown, mismatched or out-of-range client requests.
TArray<uint8> EncodeRequest(const FMessage& Message);

#if WITH_DEV_AUTOMATION_TESTS && WITH_EDITOR
// Only the shared test vectors use version 0 and sample world descriptors.
TOptional<FMessage> DecodeFixture(TConstArrayView<uint8> Bytes);
#endif
}
