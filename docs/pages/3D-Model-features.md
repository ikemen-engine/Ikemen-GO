# Overview
Ikemen GO uses the [glTF](https://www.khronos.org/Gltf) format (in either .glb or .gltf extensions) for loading and displaying 3D assets. Modelling programs such as [Blender](https://www.blender.org/) can export to this format. Ikemen GO can display 3D models in stages and in any screenpack or storyboard background.

# Standard Features
Refer to the [glTF™ 2.0 Specification](https://registry.khronos.org/glTF/specs/2.0/glTF-2.0.html) for the full set of glTF 2.0 features.

Details about the standard glTF features supported by Ikemen GO:
* **COLOR_n** - Only COLOR_0 is supported
* **TEXCOORD_n** - Multiple texture coordinates are not supported. All textures use TEXCOORD_0
* **JOINTS_n,WEIGHTS_n** - Up to 2 sets of joints and weights are supported
* **Morph Target Animation** - Up to 8 active morphed attributes per primitive are supported

# Supported glTF Extensions
The following glTF extensions are supported:
* [KHR_animation_pointer](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_animation_pointer/README.md)
* [KHR_lights_punctual](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_lights_punctual/README.md)
(Up to 4 light sources are supported)
* [KHR_materials_unlit](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_materials_unlit/README.md)
* [KHR_texture_transform](https://github.com/KhronosGroup/glTF/blob/main/extensions/2.0/Khronos/KHR_texture_transform/README.md)

# Extras / Custom Properties
In addition to the extensions mentioned above, Ikemen GO can further tweak the rendering behavior per object using the glTF "extras" field.

## trans
>Values: string of "ADD"/"SUB"/"MUL"/"NONE"
>Default: "NONE"

Applies to nodes. Renders the object with the specified blending mode.

## id
>Values: integer
>Default: 0

Applies to nodes and animations. ID number used by the BGCtrl3D background controller.
Nodes and animations without an ID use 0.

## loopCount
>Values: integer
>Default: -1

Applies to animations. Number of times the animation loops. -1 loops forever.
The name is case-sensitive. Note the capital C.

## enabled
>Values: number or string of "1"/"0"/"true"/"false" (deprecated), boolean (nightly build only)
>Default: "1" or true

Applies to animations. Controls whether the animation plays.

## castShadow
>Values: number or string of "1"/"0"/"true"/"false" (deprecated), boolean (nightly build only)
>Default: "1" or true

Applies to nodes. Controls whether the object casts shadows.
Objects that use `disableZTest`, `disableZWrite` or a `trans` other than "NONE" never cast shadows.

## shadowMapBias:
>Values: float
>Default: 0.02

Applies to lights. Sets the shadow map bias of the light.
Increase it to reduce shadow acne (dark patterns on lit surfaces). Decrease it to reduce peter panning (shadows detached from their objects).

## shadowMapNear, shadowMapFar, shadowMapBottom, shadowMapTop, shadowMapLeft, shadowMapRight:
>Values: float
>Default: 0.1 (point/spot lights)/-20 (directional lights), 50, -20, 20, -20, 20

Applies to lights. Sets the area covered by the shadow map. It should cover all visible objects for shadows to look correct.
Point and spot lights only use shadowMapNear and shadowMapFar.
A value of 0 uses the default.

## shadowPCFStrength (nightly build only)
>Values: float
>Default: 0.0 (disabled)

Applies to lights, defines the strength to apply to PCF antialiasing for shadows. Set to 0.0 or leave unset to disable shadow antialiasing (default).

## disableZTest
>Values: number or string of "1"/"0"/"true"/"false" (deprecated), boolean (nightly build only)
>Default: "0" or false

Applies to nodes. Disables depth testing, so the object ignores what was drawn before it.
Anything drawn later can cover it. Not recommended for most models.

## disableZWrite
>Values: number or string of "1"/"0"/"true"/"false" (deprecated), boolean (nightly build only)
>Default: "0" or false

Applies to nodes. Disables writing to the depth buffer. Useful for 2D elements in the model.

## layerNumber
>Values: integer
>Default: 0 (screenpack or storyboard model / scene 0 of stage model), 1 (scene 1 of stage model)

Applies to nodes. Sets the layer the node is drawn on. Valid values are -1 (stage models only), 0 and 1.

## meshOutline
>Values: float
>Default: 0

Applies to nodes. Draws an outline around the mesh if the value is greater than 0. Larger values draw a thicker outline.

# Custom Attributes
## _OUTLINE_ATTRIBUTE
>Values: vec4
>Default: (0,0,0,0)

Has no effect when the mesh outline is not enabled.
xyz sets the direction each vertex is extruded in, and w sets the amount.
Without this attribute, or where w is 0, vertices are extruded along their normals.

# Mesh Outline
Ikemen GO uses the inverted hull method to draw mesh outlines. **This method only works on opaque meshes with back face culling**.

Set the ```meshOutline``` property of the node to a value greater than 0 to enable the outline. By default, back face vertices are extruded along their normals. Geometry with sharp edges usually needs the ```_OUTLINE_ATTRIBUTE``` custom attribute to adjust the direction.