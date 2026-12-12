"""Render the display model of Central station with Blender 4.3 and Cycles.

    blender -b --factory-startup --python-exit-code 1 -P hack/website-station.py

Requires DejaVu Sans Bold. Set STATION_FONT to override its location.
This is an offline authoring tool. The website only loads central.webp.
"""

import os
import random
from pathlib import Path

import bpy as b
from mathutils import Vector
from math import sin, cos, pi

if not b.app.background:
    raise RuntimeError("Run as a background job with blender -b")

b.ops.wm.read_factory_settings(use_empty=True)
sc = b.context.scene
sc.render.engine = "CYCLES"
sc.cycles.samples = int(os.getenv("SAMPLES", 100))
sc.cycles.use_denoising = False
sc.cycles.max_bounces = 6
W = int(os.getenv("WIDTH", 1600))
H = round(W * 0.8)
sc.render.resolution_x = W
sc.render.resolution_y = H
sc.render.resolution_percentage = 100
sc.render.film_transparent = True
sc.render.image_settings.file_format = "WEBP"
sc.render.image_settings.quality = 92
sc.render.image_settings.color_mode = "RGBA"
sc.render.filepath = str(
    Path(__file__).resolve().parents[1] / "website/img/central.webp"
)
sc.world = b.data.worlds.new("Sky")
sc.world.use_nodes = True
sky = sc.world.node_tree.nodes["Background"]
sky.inputs[0].default_value = (0.82, 0.9, 1, 1)
sky.inputs[1].default_value = 1.04
sc.view_settings.view_transform = "AgX"
sc.view_settings.look = "AgX - Medium High Contrast"
sc.view_settings.exposure = -0.25


def light(pos, power, size):
    data = b.data.lights.new("day", "AREA")
    data.energy = power
    data.shape = "DISK"
    data.size = size
    data.color = (1, 0.936, 0.852)
    obj = b.data.objects.new("day", data)
    sc.collection.objects.link(obj)
    obj.location = pos
    obj.rotation_euler = Vector(pos).to_track_quat("Z", "Y").to_euler()


light((-10, -9, 21), 5670, 6)
light((8, 6, 16), 2200, 7)
b.ops.object.camera_add()
cam = b.context.object
cam.data.type = "ORTHO"
cam.data.ortho_scale = 23.32
target = Vector((0, 0, 1.56))
eye = Vector((14, -23, 18.3))
cam.location = target + eye
cam.rotation_euler = eye.to_track_quat("Z", "Y").to_euler()
sc.camera = cam
random.seed(3)


def paint(name, hexstr, metal=0, rough=0.35):
    mat = b.data.materials.new(name)
    mat.use_nodes = True
    surf = mat.node_tree.nodes["Principled BSDF"]
    rgb = [(p / 255) ** 2.2 for p in bytes.fromhex(hexstr)]
    surf.inputs["Base Color"].default_value = (*rgb, 1)
    surf.inputs["Roughness"].default_value = rough
    surf.inputs["Metallic"].default_value = metal
    return mat


white = paint("Chalk", "F6F4EE")
chalk = paint("Concrete", "CECDCD")
dark = paint("Graphite", "212536")
steel = paint("Aluminium", "9BA1AF", 0.52)
zinc = paint("Zinc", "6B7183", 0.52)
rubber = paint("Tires", "151620")
road = paint("Asphalt", "595A65", 0, 0.82)
glass = paint("Windows", "0E2034", 0.33, 0.135)
reflex = paint("Tint", "184062", 0.42, 0.14)
blue = paint("Ultramarine", "0C2AE9", 0.15)
navy = paint("Ultramarine shade", "161585", 0.2)
yellow = paint("Sun", "FFBB00", 0.07)
pink = paint("Lacquer", "E3005A", 0.15)
green = paint("Jade", "00A66A", 0.1)
emerald = paint("Evergreen", "007357")
maple = paint("Maple", "CD854C")
honey = paint("Oak", "E6A350")
ink = paint("Lettering", "111320")
ivory = paint("Lights", "FFF8D6")
ivory.node_tree.nodes["Principled BSDF"].inputs["Emission Color"].default_value = (
    1,
    0.86,
    0.54,
    1,
)
ivory.node_tree.nodes["Principled BSDF"].inputs["Emission Strength"].default_value = 2.2


def finish(obj, mat):
    obj.data.materials.append(mat)
    return obj


def box(x, y, z, a, d, h, mat, bevel=0.014):
    b.ops.mesh.primitive_cube_add(size=1, location=(x, y, z))
    obj = b.context.object
    for v in obj.data.vertices:
        v.co.x *= a
        v.co.y *= d
        v.co.z *= h
    if bevel:
        mod = obj.modifiers.new("edges", "BEVEL")
        mod.width = min(a * 0.45, d * 0.45, h * 0.45, bevel)
        mod.segments = 3
        mod.harden_normals = True
    return finish(obj, mat)


def cyl(x, y, z, r, h, mat, axis="z", segments=20):
    b.ops.mesh.primitive_cylinder_add(
        radius=r,
        depth=h,
        vertices=segments,
        location=(x, y, z),
        rotation={"x": (0, pi / 2, 0), "y": (pi / 2, 0, 0), "z": (0, 0, 0)}[axis],
    )
    return finish(b.context.object, mat)


def orb(x, y, z, r, mat, s=1):
    b.ops.mesh.primitive_uv_sphere_add(
        radius=r, segments=16, ring_count=10, location=(x, y, z)
    )
    obj = finish(b.context.object, mat)
    obj.scale.z = s
    for p in obj.data.polygons:
        p.use_smooth = True
    return obj


font = b.data.fonts.load(
    os.getenv("STATION_FONT", "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf")
)


def text(x, y, z, body, size, mat, side=False):
    b.ops.object.text_add(
        location=(x, y, z), rotation=(pi / 2, 0, pi / 2 if side else 0)
    )
    obj = b.context.object
    obj.data.body = body
    obj.data.font = font
    obj.data.size = size
    obj.data.align_x = "CENTER"
    obj.data.align_y = "CENTER"
    return finish(obj, mat)


def person(x, y, z, color, travel=1):
    skin = random.choice((maple, honey, chalk))
    for k in (-1, 1):
        box(x + k * 0.064, y + k * 0.03, z + 0.173, 0.094, 0.115, 0.32, navy, 0.04)
        box(
            x + k * 0.064,
            y + k * 0.03 - 0.024,
            z + 0.04,
            0.105,
            0.15,
            0.07,
            rubber,
            0.025,
        )
        box(x + k * 0.137, y - k * 0.03, z + 0.422, 0.079, 0.095, 0.243, color, 0.039)
    box(x, y, z + 0.426, 0.235, 0.176, 0.30, color, 0.068)
    orb(x, y, z + 0.663, 0.104, skin, 1.08)
    orb(x, y + 0.017, z + 0.722, 0.105, dark, 0.72)
    if travel:
        box(
            x + 0.25,
            y + 0.04,
            z + 0.145,
            0.15,
            0.20,
            0.27,
            random.choice([blue, yellow, green, dark]),
            0.034,
        )
        box(x + 0.25, y + 0.04, z + 0.328, 0.035, 0.045, 0.15, steel)


def tree(x, y, z, r=0.68):
    box(x, y, z + 0.105, 1.06, 1.06, 0.21, white, 0.055)
    box(x, y, z + 0.21, 0.91, 0.91, 0.036, emerald)
    cyl(x, y, z + 0.93, 0.091, 1.58, maple)
    for k in range(3):
        orb(
            x + r * 0.36 * cos(2 * pi * k / 3),
            y + r * 0.36 * sin(2 * pi * k / 3),
            z + 1.65 + 0.07 * k,
            r * 0.76,
            (emerald, green, emerald)[k],
            1.22,
        )
    orb(x - 0.045, y, z + 2.21, r * 0.79, green, 1.04)


def bench(x, y, z):
    for k in (-1, 1):
        box(x + k * 0.605, y, z + 0.117, 0.1, 0.4, 0.234, steel)
    for i in range(3):
        box(x, y - 0.15 + i * 0.15, z + 0.249, 1.68, 0.125, 0.064, honey)
        box(x, y + 0.209, z + 0.32 + i * 0.109, 1.68, 0.055, 0.086, honey)


# Concrete foundation, platforms, tracks, catenary and street.
box(0, 0, -0.415, 18, 12, 0.79, white, 0.14)
box(0, 0, -0.806, 17.62, 11.67, 0.102, zinc, 0.06)
box(0, -4, 0, 17.98, 3.98, 0.058, road)
for x in range(-8, 9):
    box(x, -4.21, 0.031, 0.58, 0.055, 0.006, white, 0)
box(0, -5.75, 0.034, 17.96, 0.07, 0.009, white, 0)
for i in range(10):
    box(6.32, -5.6 + i * 0.36, 0.04, 1.27, 0.20, 0.014, white, 0)
for y in [-2.27, -4.01]:
    box(-0.75, y, 0.033, 6.42, 0.052, 0.009, yellow, 0)
for x in [-3.96, 2.46]:
    box(x, -3.14, 0.033, 0.052, 1.78, 0.009, yellow, 0)
for i in range(18):
    for j in range(4):
        box(i - 8.5, j - 1.5, 0.049, 0.991, 0.991, 0.164, chalk)
box(0, 4, 0.02, 17.99, 4, 0.052, zinc)
for i in range(42):
    box(-8.76 + 0.427 * i, 4, 0.099, 0.175, 2.48, 0.105, dark)
for y in (3.20, 4.80):
    box(0, y, 0.157, 17.98, 0.067, 0.14, steel)
    box(0, y, 0.235, 17.98, 0.104, 0.028, white)
box(0, 1.45, 0.46, 17.99, 2, 0.835, white, 0.04)
for i in range(18):
    box(i - 8.5, 1.49, 0.892, 0.99, 1.96, 0.048, chalk)
    box(i - 8.5, 2.123, 0.932, 0.99, 0.148, 0.019, yellow, 0)
for i in range(5):
    box(
        2.44,
        -0.985 + 0.31 * i,
        0.13 + 0.077 * (i + 1),
        2.95,
        0.32,
        0.153 * (i + 1),
        white,
    )
for i in [-1, 1]:
    for j in range(3):
        cyl(2.44 + i * 1.41, -0.995 + 0.62 * j, 0.65 + j * 0.296, 0.029, 0.748, zinc)
    box(2.44 + i * 1.41, -0.376, 1.33, 0.052, 1.63, 0.068, steel).rotation_euler.x = (
        0.453
    )
for x in [-8.65, 7.99]:
    cyl(x, 5.63, 2.15, 0.095, 4.3, steel)
    box(x, 4.52, 4.203, 0.134, 2.38, 0.115, steel)
    box(x, 4, 4.06, 0.058, 0.067, 0.3, dark)
for y in [4.0, 5.64]:
    cyl(-0.33, y, 4.02, 0.024, 16.65, zinc, "x")
# Two connected cars with wraparound glazing.
for x in [-5.59, 1.50]:
    y = 4
    box(x, y, 0.565, 6.65, 1.81, 0.482, dark, 0.11)
    for u in (-2.32, 2.32):
        for v in [-0.23, 0.23]:
            cyl(x + u + v, y, 0.428, 0.216, 1.94, rubber, "y")
    box(x, y, 1.62, 6.99, 2.17, 1.925, yellow, 0.225)
    box(x, y, 2.079, 7.011, 2.19, 0.816, glass, 0.148)
    box(x, y, 2.567, 6.77, 1.98, 0.241, white, 0.14)
    box(x, y, 2.7, 3.29, 1.54, 0.18, steel, 0.052)
    for j in range(-8, 9):
        box(x + j * 0.169, y, 2.797, 0.063, 1.32, 0.042, dark)
    for u in (-2.17, 2.17):
        box(x + u, y - 1.09, 1.58, 0.979, 0.086, 1.67, dark)
        for k in [-1, 1]:
            box(x + u + k * 0.229, y - 1.14, 1.58, 0.408, 0.042, 1.55, white)
            box(x + u + k * 0.229, y - 1.167, 1.804, 0.316, 0.025, 0.885, reflex, 0.026)
    for u in (-1.25, -0.45, 0.45, 1.25):
        box(x + u, y - 1.113, 2.049, 0.683, 0.029, 0.56, reflex, 0.025)
        box(x + u - 0.315, y - 1.134, 2.049, 0.03, 0.023, 0.55, steel)
    box(x, y - 1.089, 1.12, 3, 0.023, 0.098, white)
    for v in [-0.64, 0.64]:
        box(x + 3.49, y + v, 1.26, 0.08, 0.428, 0.197, ivory, 0.046)
    box(x + 3.5, y, 1.008, 0.16, 0.76, 0.19, dark)
    text(x + 3.517, y, 2.21, "CENTRAL", 0.214, ivory, True)
box(-2.04, 4, 1.59, 0.36, 2, 1.76, rubber)
box(4.986, 4, 1.785, 0.083, 1.47, 0.112, dark)
box(4.978, 4, 0.828, 0.104, 1.68, 0.125, dark)
box(6.94, 1.53, 1.234, 1.847, 0.648, 0.623, blue, 0.057)
text(6.94, 1.198, 1.26, "Central", 0.442, white)
for x in (4.38, 4.646):
    box(x, 2.89, 2.05, 0.05, 0.055, 0.793, yellow)

# A blue station clock and signage.
clockStart = set(sc.objects)
box(6.42, 1.4, 3.52, 1.93, 1.74, 5.3, blue, 0.057)
box(6.42, 1.40, 6.20, 2.07, 1.88, 0.18, navy)
for i in range(8):
    box(7.391, 0.66 + i * 0.21, 3.405, 0.066, 0.094, 5.13, navy)
for y, r, mat in [(0.5, 0.828, dark), (0.436, 0.744, white)]:
    cyl(6.42, y, 5.126, r, 0.129, mat, "y", 64)
for i in range(12):
    a = i * pi / 6
    box(
        6.42 + 0.612 * sin(a), 0.358, 5.126 + 0.612 * cos(a), 0.054, 0.024, 0.139, ink
    ).rotation_euler.y = a
for a, l, w, col in [
    (1.26, 0.56, 0.056, dark),
    (-0.38, 0.403, 0.081, dark),
    (2.7, 0.564, 0.033, pink),
]:
    box(
        6.42 + sin(a) * l / 2, 0.334, 5.126 + cos(a) * l / 2, w, 0.036, l, col
    ).rotation_euler.y = a
cyl(6.42, 0.291, 5.126, 0.065, 0.09, pink, "y")
text(6.42, 0.517, 3.61, "Central", 0.531, white)
text(6.42, 0.517, 2.41, "1", 1.62, white)
for o in set(sc.objects) - clockStart:
    o.location.y += 2.35
    o.location.z -= 0.62
box(6.42, 3.75, 0.254, 2.1, 1.858, 0.502, navy)
# Platform roof and glazed windbreak.
for x in (-7.93, -4.22, -0.52):
    box(x, 1.21, 2.05, 0.136, 0.162, 2.28, steel)
    box(x, 1.22, 3.146, 0.146, 2.55, 0.18, white)
box(-4.22, 1.22, 3.287, 8.91, 2.61, 0.172, blue, 0.049)
for i in range(14):
    box(-8.4 + i * 0.64, 1.22, 3.379, 0.027, 2.48, 0.029, navy)
box(-4.22, -0.125, 3.238, 8.85, 0.092, 0.375, blue)
text(-6.48, -0.182, 3.23, "Central", 0.463, white)
text(-1.238, -0.182, 3.23, "Platform 1", 0.31, white)
bench(-2.15, 1.453, 0.92)
for x in [-7.27, -6.79, -4.35, -3.73, -0.17, 0.54, 1.1, 3.25, 4.4]:
    person(
        x,
        random.uniform(0.91, 1.57),
        0.923,
        random.choice([white, pink, green, yellow, blue]),
    )
for x, y in [(-7.71, -0.54), (-5.96, -0.55), (8.07, -0.54), (4.87, -0.56)]:
    tree(x, y, 0.135, 0.69 if x < 0 else 0.60)
bench(-4.27, -0.32, 0.136)
person(-3.31, -0.85, 0.142, yellow)
person(-2.8, -0.947, 0.142, dark)
person(2.1, -0.402, 0.596, blue)
person(1.63, -0.03, 0.754, pink, 0)
person(3.41, -1.62, 0.14, green)
# Exterior bus stop marker.
cyl(-2.21, -1.762, 1.14, 0.054, 2.012, zinc)
box(-2.21, -1.76, 1.83, 0.682, 0.145, 0.83, yellow, 0.034)
text(-2.21, -1.839, 1.83, "N8", 0.52, ink)
for x in (-8.795, 8.767):
    cyl(x, -1.819, 1.616, 0.052, 3, zinc)
    cyl(x, -2.14, 3.088, 0.05, 0.708, steel, "y")
    box(x, -2.471, 3.037, 0.345, 0.651, 0.126, white, 0.048)
# Bus with route number, doors, lights, hubs and mirrors.
x = -0.46
y = -3.12
box(x, y, 0.426, 5.34, 1.315, 0.396, rubber, 0.103)
box(x, y, 1.093, 5.52, 1.425, 1.69, pink, 0.133)
box(x, y, 1.427, 5.552, 1.46, 0.86, glass, 0.08)
box(x, y, 1.934, 5.418, 1.376, 0.129, white, 0.074)
box(x - 0.63, y, 2.044, 2.508, 1.10, 0.131, chalk, 0.052)
for i in range(3):
    cyl(x - 1.39 + i * 0.74, y, 2.126, 0.325, 0.061, zinc)
    cyl(x - 1.39 + i * 0.74, y, 2.171, 0.227, 0.03, dark)
    cyl(x - 1.39 + i * 0.74, y, 2.196, 0.099, 0.026, steel)
for u in (-1.715, 1.64):
    cyl(x + u, y, 0.397, 0.38, 1.5, rubber, "y", 32)
    cyl(x + u, y - 0.771, 0.397, 0.247, 0.062, steel, "y", 32)
    cyl(x + u, y - 0.811, 0.397, 0.154, 0.055, zinc, "y")
    for j in range(6):
        cyl(
            x + u + 0.113 * sin(j * pi / 3),
            y - 0.845,
            0.397 + 0.113 * cos(j * pi / 3),
            0.023,
            0.024,
            white,
            "y",
        )
for i in range(-3, 4):
    box(x + 0.732 * i - 0.115, y - 0.739, 1.424, 0.617, 0.033, 0.545, reflex, 0.036)
    box(x + 0.732 * i - 0.447, y - 0.728, 1.424, 0.048, 0.045, 0.80, ink)
for i in [-1, 1]:
    box(x + 2.749, y + i * 0.429, 0.707, 0.068, 0.356, 0.161, ivory, 0.03)
    box(x + 2.745, y + i * 0.79, 1.637, 0.143, 0.289, 0.085, dark)
    box(x + 2.77, y + i * 0.888, 1.481, 0.097, 0.171, 0.29, dark)
box(x + 2.745, y, 0.458, 0.106, 1.29, 0.129, dark)
box(x + 2.809, y, 0.486, 0.03, 0.37, 0.09, yellow)
box(x - 0.74, y - 0.777, 1.465, 0.943, 0.027, 0.369, ink)
text(x - 0.74, y - 0.801, 1.46, "N8", 0.406, yellow)
text(x + 2.783, y, 1.648, "N8   PARK", 0.254, yellow, True)
for i in range(7):
    box(x - 2.332, y - 0.716, 0.622 + 0.04 * i, 0.592, 0.023, 0.021, dark)
# Make the station geometry available for an overlay drawn in the same projection.
from bpy_extras.object_utils import world_to_camera_view

b.context.view_layer.update()
for pt in [
    (1.51, 2.92, 1.6),
    (1.51, 1.51, 1.01),
    (2.51, 0.19, 1),
    (2.51, -1.6, 0.33),
    (1.81, -2.44, 0.88),
]:
    q = world_to_camera_view(sc, cam, Vector(pt))
    print("Waypoints", round(q.x * 1000), round((1 - q.y) * 800))
b.ops.render.render(write_still=True)
