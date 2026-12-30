#pragma once

#include "CoreMinimal.h"

class AActor;
class UMaterialInterface;
namespace Voxilian::Client
{
struct FWorldState;

// Build the visible skin of the published chunks. Collision and the
// authority for material queries stay with the session.
void BuildMarket(AActor& Actor, const FWorldState& World, UMaterialInterface* Plain);
}
