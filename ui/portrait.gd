extends Control

const Character := preload("res://world/character.gd")
var draft: Character

func _draw() -> void:
    var skin := Color(["d99b69", "754936", "f9c698", "a96640", "edb1a1"][draft.skin_tone])
    var hair := Color(["643f32", "b2b6c4", "e8b549", "282032", "c05232"][draft.hair_color])
    var eye := Color("172538")
    draw_set_transform(Vector2(3, 5), 0, Vector2(4, 4))
    draw_rect(Rect2(0, 0, 24, 24), Color("254053"))
    draw_rect(Rect2(2 + draft.gender, 19, 20 - 2 * draft.gender, 5), Color("327e80"))
    draw_rect(Rect2(9, 17, 6, 5), skin.darkened(0.2))
    draw_rect(Rect2(5, 4, 14, 14), skin)
    draw_rect(Rect2(7, 16, 10, 3), skin)
    if draft.hair_style < 3:
        draw_rect(Rect2(4, 2, 16, 5), hair)
        draw_rect(Rect2(4, 5, 2, 6), hair)
        draw_rect(Rect2(18, 5, 2, 6), hair)
        if draft.hair_style == 1:
            draw_rect(Rect2(6, 7, 5, 2), hair)
        if draft.hair_style == 2:
            for x in [3, 18]:
                draw_rect(Rect2(x, 5, 3, 15), hair)
    for x in [7, 14]:
        draw_rect(Rect2(x, 9, 3, draft.parts[0] + 1), hair.darkened(0.2))
        draw_rect(Rect2(x, 11, 3, 2), Color.WHITE)
        draw_rect(Rect2(x + draft.parts[1], 11, 1, 2), eye)
    draw_rect(Rect2(11, 13, 1 + draft.parts[2], 1), skin.darkened(0.24))
    draw_rect(Rect2(10, 15, 3 + draft.parts[3], 1), skin.darkened(0.5))
    if draft.parts[4]:
        draw_rect(Rect2(7, 14, draft.parts[4], 1), Color("bb5343"))
