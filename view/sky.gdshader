shader_type sky;

// A stepped coastline and pixel clouds keep the small practice island legible.
float hash(vec2 p) {
    vec3 n = fract(p.xyx * 0.1031);
    n += dot(n, n.yzx + 33.33);
    return fract((n.x + n.y) * n.z);
}

float hills(vec2 p) {
    vec2 c = floor(p);
    vec2 f = smoothstep(vec2(0.0), vec2(1.0), fract(p));
    return mix(mix(hash(c), hash(c + vec2(1, 0)), f.x),
        mix(hash(c + vec2(0, 1)), hash(c + vec2(1, 1)), f.x), f.y);
}

void sky() {
    vec3 ray = normalize(floor(EYEDIR * 174.0) + 0.5);
    float h = ray.y;
    vec2 coast = ray.xz;
    float glow = max(dot(ray, normalize(vec3(0.64, 0.30, -1.0))), 0.0);
    vec3 sky = mix(vec3(1.0, 0.88, 0.69), vec3(0.19, 0.54, 0.82), smoothstep(-0.15, 0.60, h));
    sky += vec3(0.28, 0.16, 0.04) * pow(glow, 28.0);
    if (glow > 0.998) { sky = vec3(1.0, 0.99, 0.83); }
    if (h > 0.055) {
        vec2 p = coast * 2.3 / (h + 0.27);
        float cloud = hills(p) + 0.23 * hills(p * 3.4);
        if (cloud > 0.72) {
            vec3 white = cloud > 0.78 ? vec3(1.0, 0.97, 0.86) : vec3(0.95, 0.86, 0.79);
            sky = mix(sky, white, smoothstep(0.055, 0.17, h) * 0.88);
        }
    }
    if (h < 0.22 * hills(coast * 6.0) + 0.035 * hills(coast * 23.0) - 0.04) {
        sky = vec3(0.54, 0.68, 0.75) + glow * 0.12;
    }
    if (h < 0.13 * hills(coast * 8.0 + 5.0) + 0.025 * hills(coast * 32.0) - 0.055) {
        sky = vec3(0.29, 0.53, 0.59) + glow * 0.12;
    }
    if (h < 0.0) {
        sky = mix(vec3(0.41, 0.72, 0.78), vec3(0.10, 0.45, 0.57), smoothstep(0.0, 0.46, -h));
        float waves = hash(floor(vec2(ray.x * 26.0 + ray.z * 15.0, h * 115.0)));
        sky += (waves - 0.5) * 0.04 + step(0.93, waves) * (0.09 + pow(glow, 12.0) * 0.45);
    }
    COLOR = sky;
}
