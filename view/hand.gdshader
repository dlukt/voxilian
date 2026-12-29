shader_type spatial;
render_mode shadows_disabled, fog_disabled, specular_disabled;

// The hand has a fixed lens and occupies a narrow depth range next to
// the eye. Walls can approach the player without slicing through the grip.
void vertex() {
    vec4 eye = MODELVIEW_MATRIX * vec4(VERTEX, 1.0);
    float aspect = VIEWPORT_SIZE.y / VIEWPORT_SIZE.x;
    float fit = min(1.0, 0.72 / aspect);
    vec2 anchor = vec2(0.765, -1.0 + 0.135 * fit);
    vec2 shape = eye.xy * vec2(aspect, 1.0) * (2.64 * fit);
    POSITION = vec4(shape + anchor * (-eye.z), (1.0 + eye.z * 0.006) * (-eye.z), -eye.z);
    POSITION.y *= sign(PROJECTION_MATRIX[1][1]);
}

void fragment() {
    ALBEDO = COLOR.rgb;
    ROUGHNESS = 1.0;
}
