#pragma once

#include "CoreMinimal.h"

namespace Voxilian
{
// Read the same raw ASCII bytes as the Go fixture harness.
inline TArray<uint8> DecodeFixtureHex(TConstArrayView<uint8> Hex)
{
    TArray<uint8> Bytes;
    int32 High = -1;
    for (uint8 C : Hex)
    {
        if (C == ' ' || C == '\t' || C == '\r' || C == '\n') { continue; }
        if (!(C >= '0' && C <= '9') && !(C >= 'a' && C <= 'f')) { return {}; }
        const int32 Value = C <= '9' ? C - '0' : C - 'a' + 10;
        if (High < 0) { High = Value; }
        else { Bytes.Add(uint8(High * 16 + Value)); High = -1; }
    }
    if (High >= 0) { return {}; }
    return Bytes;
}
}
