#pragma once

#include "Styling/CoreStyle.h"
#include "Widgets/Text/STextBlock.h"

namespace Voxilian::Client::PanelStyle
{
inline const FLinearColor Night(.005f, .016f, .023f);
inline const FLinearColor Parchment(.98f, .94f, .83f);
inline const FLinearColor BrassLight(.96f, .66f, .29f);
inline const FLinearColor Mint(.44f, .84f, .75f);
inline const FLinearColor Haze(.65f, .76f, .77f);

inline FSlateFontInfo Face(int32 Size, bool bBold = false)
{
    return FCoreStyle::GetDefaultFontStyle(bBold ? TEXT("Bold") : TEXT("Regular"), Size);
}

inline TSharedRef<STextBlock> Label(const FString& Text, int32 Size, FLinearColor Color, bool bBold = false)
{
    return SNew(STextBlock).Font(Face(Size, bBold)).Text(FText::FromString(Text)).ColorAndOpacity(Color);
}
}
