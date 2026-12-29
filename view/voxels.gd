extends MultiMeshInstance3D

# One draw call per joint. Coordinates in the model sketches are 5 cm units.
const UNIT := 0.05
static var _cube: BoxMesh
var _transforms: Array[Transform3D] = []
var _colors := PackedColorArray()

func box(x: float, y: float, z: float, w: float, h: float, d: float, ink: String, tilt := 0.0) -> void:
    var basis3 := Basis.from_scale(Vector3(w, h, d) * UNIT)
    if tilt:
        basis3 = basis3.rotated(Vector3.BACK, tilt)
    _transforms.append(Transform3D(basis3, Vector3(x, y, z) * UNIT))
    _colors.append(Color(ink))

func build() -> void:
    if _cube == null:
        var cloth := StandardMaterial3D.new()
        cloth.vertex_color_use_as_albedo = true
        cloth.roughness = 1.0
        _cube = BoxMesh.new()
        _cube.material = cloth
    multimesh = MultiMesh.new()
    multimesh.transform_format = MultiMesh.TRANSFORM_3D
    multimesh.use_colors = true
    multimesh.mesh = _cube
    multimesh.instance_count = _transforms.size()
    for i in _transforms.size():
        multimesh.set_instance_transform(i, _transforms[i])
        multimesh.set_instance_color(i, _colors[i])
    _transforms.clear()
    _colors.clear()
