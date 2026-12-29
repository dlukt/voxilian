shader_type spatial;
render_mode diffuse_lambert, specular_disabled;

uniform bool reduced_motion = false;

varying vec3 world_pos;
varying vec3 face;

void vertex() {
    world_pos = (MODEL_MATRIX * vec4(VERTEX, 1.0)).xyz;
    face = NORMAL;
}

float noise_at(vec2 p) {
    vec3 n = fract(p.xyx * vec3(0.1031, 0.1030, 0.0973));
    n += dot(n, n.yzx + 33.33);
    return fract((n.x + n.y) * n.z);
}

void fragment() {
    // All chunks share one opaque material. Tile coordinates stay aligned at seams.
    int id = int(round(COLOR.a * 255.0));
    vec2 p = abs(face.y) > 0.5 ? world_pos.xz :
        vec2(abs(face.x) > 0.5 ? world_pos.z : world_pos.x, -world_pos.y);
    vec2 pix = floor(p * 16.0);
    float grain = noise_at(pix) - 0.5;
    float detail = 1.0 - smoothstep(0.04, 0.18, length(fwidth(p)));
    float tone = 1.0 + grain * 0.09;
    vec3 tint = COLOR.rgb;

    if (id == 1 || id == 11 || id == 26) { // grass, leaves and moss
        float patch = noise_at(floor(p * 3.0));
        tone += (patch - 0.5) * 0.14 + grain * 0.09;
        if (grain > 0.43) {
            tint += vec3(0.08, 0.05, -0.02);
        }
    } else if (id == 9) { // staggered boards with a lit top edge and iron pegs
        vec2 board = vec2(pix.x + 8.0 * mod(floor(pix.y / 4.0), 2.0), pix.y);
        vec2 within = mod(board, vec2(16.0, 4.0));
        tone += (noise_at(floor(board / vec2(16.0, 4.0))) - 0.5) * 0.23;
        tone += (noise_at(vec2(floor(pix.x / 6.0), pix.y)) - 0.5) * 0.13;
        if (within.y == 0.0) { tone += 0.15; }
        if (within.y == 3.0 || within.x == 0.0) { tone *= 0.64; }
        if (within.y == 1.0 && within.x == 2.0) { tone *= 0.46; }
    } else if (id == 10) { // timber
        vec2 rings = abs(mod(pix, 16.0) - 7.5);
        float bark = abs(face.y) > 0.5 ? max(rings.x, rings.y) : pix.x;
        tone += (noise_at(vec2(bark, floor(p.y))) - 0.5) * 0.36;
        if (abs(face.y) < 0.5) {
            float y = mod(pix.y, 48.0);
            if (y < 3.0 || y > 44.0) {
                tint = vec3(0.23, 0.18, 0.21);
                if (y == 1.0 || y == 46.0) { tint = vec3(0.93, 0.62, 0.31); }
            }
        }
    } else if (id == 13) { // Dyed canvas with a stitched hem.
        bool blue = world_pos.x < 0.0 || world_pos.z < -4.5;
        vec3 dye = blue ? vec3(0.09, 0.50, 0.54) : vec3(0.82, 0.24, 0.20);
        float band = abs(face.x) > 0.5 ? world_pos.z : world_pos.x;
        float stripe = mod(floor(band * 2.0), 2.0);
        tint = mix(tint, dye, stripe);
        tone *= 0.92 + 0.08 * step(0.09, fract(band * 2.0));
        if (abs(face.y) < 0.5 && fract(world_pos.y) < 0.16) {
            tint = mix(vec3(0.30, 0.12, 0.16), vec3(0.99, 0.72, 0.31),
                step(0.06, fract(world_pos.y)));
        }
    } else if (id == 4 || id == 5 || id == 6 || id == 7 || id == 25 || id == 31) {
        vec2 scale = id == 6 ? vec2(2.0, 4.0) : vec2(1.0, 2.0);
        vec2 tile = p * scale;
        tile.x += mod(floor(tile.y), 2.0) * 0.5;
        vec2 edge = fract(tile) / scale;
        tone += (noise_at(floor(tile)) - 0.5) * 0.15;
        if (min(edge.x, edge.y) < 0.025) { tone *= 0.73; }
        else if (edge.y < 0.05) { tone *= 1.10; }
        if (id == 5 && abs(face.y) < 0.5) {
            float y = fract(world_pos.y / 3.0);
            if (y < 0.08 || y > 0.88) {
                tint = vec3(0.14, 0.22, 0.32);
                if (y > 0.898 && y < 0.92) { tint = vec3(0.98, 0.64, 0.32); }
            }
        }
    } else if (id == 8) {
        float time = reduced_motion ? 0.0 : floor(TIME * 3.0);
        tone += step(0.83, noise_at(floor((pix + vec2(time, 0.0)) / vec2(6.0, 1.0)))) * 0.22;
    } else if (id == 24 || id == 21 || id == 23) {
        float time = reduced_motion ? 0.0 : floor(TIME * 8.0);
        vec2 cell = floor((pix + vec2(0.0, time)) / vec2(3.0, 7.0));
        float energy = noise_at(cell) * 0.9 + grain * 0.10;
        vec3 light = id == 21 ? vec3(1.0, 0.78, 0.23) : vec3(0.49, 1.0, 0.98);
        tint = mix(tint * 0.66, light, energy);
        EMISSION = tint * (0.34 + 0.28 * energy);
    }
    ALBEDO = mix(COLOR.rgb, tint * tone, max(detail, (id == 13 || id == 24) ? 0.95 : 0.0));
}
