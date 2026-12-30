#pragma once

#if UE_BUILD_DEVELOPMENT
#include "MovementV1.h"

namespace Voxilian::ForestRun
{
inline constexpr int32 Lap = 60 * FWalkState::Rate;
inline constexpr int32 Shots[] = {0, 29, 100, 143, 191, 235, 317, 406, 467, 551, 631, 828, 912, 960, 986, 1095};

FWalkInput Input(int32 T);
bool OnCourse(int32 T, const FWalkState& Walker);
FRotator View(double T);
}
#endif
