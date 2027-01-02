// This is almost identical to render_gles.go except it uses a VAO
// for GLES 3.2 which is the main version that runs on modern
// Android (ARM). Work adapted from Leon Kasovan

//go:build android

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	mgl "github.com/go-gl/mathgl/mgl32"
	gl "github.com/leonkasovan/gl/v3.2/gles2"
	"github.com/veandco/go-sdl2/sdl"
	"golang.org/x/mobile/exp/f32"
)

// ------------------------------------------------------------------
// ShaderProgram_GLES32

type ShaderProgram_GLES32 struct {
	program       uint32           // OpenGL handle
	attributes    map[string]int32 // Attribute name to location
	uniforms      map[string]int32 // Uniform name to location
	textures      map[string]int   // Sampler name to texture unit
	name          string           // For debugging
	custom        bool
	needsGrabPass bool
}

var shaderCompileMutex sync.Mutex

func (r *Renderer_GLES32) newShaderProgram(vert, frag, geo, name string, crashWhenFail bool) (s *ShaderProgram_GLES32, err error) {
	// LOCK THE THREAD HERE
	shaderCompileMutex.Lock()
	defer shaderCompileMutex.Unlock()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	Logcat("GLES: [LOCKED] Starting: " + name)
	var vertObj, fragObj, prog uint32

	vertObj, err = r.compileShader(gl.VERTEX_SHADER, vert)
	if err != nil {
		return nil, err
	}
	Logcat("GLES: Vertex Obj created: " + name)

	fragObj, err = r.compileShader(gl.FRAGMENT_SHADER, frag)
	if err != nil {
		return nil, err
	}
	Logcat("GLES: Frag Obj created: " + name)

	// Activate the shader if it's there
	if len(geo) > 0 {
		if geoObj, err := r.compileShader(gl.GEOMETRY_SHADER, geo); chkEX(err, "Shader compilation error on "+name+"\n", crashWhenFail) {
			return nil, err
		} else {
			if prog, err = r.linkProgram(vertObj, fragObj, geoObj); chkEX(err, "Link program error on "+name+"\n", crashWhenFail) {
				return nil, err
			}
		}
	} else {
		Logcat("GLES: Entering linkProgram...")
		prog, err = r.linkProgram(vertObj, fragObj)
		if err != nil {
			return nil, err
		}
	}

	Logcat("GLES: Program linked, creating struct...")
	s = &ShaderProgram_GLES32{program: prog, name: name}
	s.attributes = make(map[string]int32)
	s.uniforms = make(map[string]int32)
	s.textures = make(map[string]int)

	Logcat("GLES: Shader initialization complete for: " + name)
	return s, nil
}

func (r *ShaderProgram_GLES32) glStr(s string) *uint8 {
	return gl.Str(s + "\x00")
}

func (s *ShaderProgram_GLES32) RegisterAttributes(names ...string) {
	for _, name := range names {
		cstr := gl.Str(name + "\x00")
		loc := gl.GetAttribLocation(s.program, cstr)
		s.attributes[name] = loc
		Logcat(fmt.Sprintf("GLES: Attribute [%s] mapped to %d", name, loc))
	}
}

func (s *ShaderProgram_GLES32) RegisterUniforms(names ...string) {
	for _, name := range names {
		cstr := gl.Str(name + "\x00")
		loc := gl.GetUniformLocation(s.program, cstr)
		s.uniforms[name] = loc
		Logcat(fmt.Sprintf("GLES: Uniform [%s] mapped to %d", name, loc))
	}
}

func (s *ShaderProgram_GLES32) RegisterTextures(names ...string) {
	for _, name := range names {
		cstr := gl.Str(name + "\x00")
		loc := gl.GetUniformLocation(s.program, cstr)
		s.uniforms[name] = loc
		s.textures[name] = len(s.textures)
		Logcat(fmt.Sprintf("GLES: Texture [%s] mapped to %d", name, loc))
	}
}

func (r *Renderer_GLES32) compileShader(shaderType uint32, src string) (uint32, error) {
	shader := gl.CreateShader(shaderType)
	src = expandShaderIncludes(src)

	// 1. SMART HEADER INJECTION
	// GLES 3.0+ drivers REQUIRE the version to be the very first line.
	// If your file doesn't have it, we add it here.
	fullSrc := src
	if !strings.HasPrefix(strings.TrimSpace(src), "#version") {
		// Anchor to 320 es for best feature compatibility
		header := "#version 320 es\n"
		fullSrc = header + src
	}

	// Ensure null-termination for CGO
	fullSrc = fullSrc + "\x00"

	typeName := "VERTEX"
	if shaderType == gl.FRAGMENT_SHADER {
		typeName = "FRAGMENT"
	}

	Logcat(fmt.Sprintf("GLES: Compiling %s Shader...", typeName))
	// Logcat("DEBUG SHADER SRC:\n" + fullSrc) // Keep for emergencies

	// 2. MEMORY PINNING
	csource, free := gl.Strs(fullSrc)
	defer free()

	gl.ShaderSource(shader, 1, csource, nil)
	gl.CompileShader(shader)

	// 3. STATUS CHECK
	var status int32
	gl.GetShaderiv(shader, gl.COMPILE_STATUS, (*int32)(unsafe.Pointer(&status)))

	if status == 0 {
		var logLength int32
		gl.GetShaderiv(shader, gl.INFO_LOG_LENGTH, (*int32)(unsafe.Pointer(&logLength)))

		if logLength > 0 {
			logBytes := make([]byte, logLength)
			gl.GetShaderInfoLog(shader, logLength, nil, (*uint8)(unsafe.Pointer(&logBytes[0])))
			err := fmt.Errorf("GLES %s Shader Err: %s", typeName, string(logBytes))
			Logcat("GLES Error: " + err.Error())
			return 0, err
		}
		return 0, fmt.Errorf("GLES %s Shader Err: Unknown error", typeName)
	}

	Logcat(fmt.Sprintf("GLES: %s ready.", typeName))
	return shader, nil
}

func (r *Renderer_GLES32) linkProgram(params ...uint32) (program uint32, err error) {
	program = gl.CreateProgram()
	for _, param := range params {
		gl.AttachShader(program, param)
	}
	// if len(params) > 2 {
	// 	// Geometry Shader Params
	// 	gl.ProgramParameteri(program, gl.GEOMETRY_INPUT_TYPE, gl.TRIANGLES)
	// 	gl.ProgramParameteri(program, gl.GEOMETRY_OUTPUT_TYPE, gl.TRIANGLE_STRIP)
	// 	gl.ProgramParameteri(program, gl.GEOMETRY_VERTICES_OUT, 3*6)
	// }
	Logcat("GLES: Linking program...")
	gl.LinkProgram(program)
	// Mark shaders for deletion when the program is deleted
	for _, param := range params {
		gl.DetachShader(program, param)
		gl.DeleteShader(param)
	}

	var ok int32
	gl.GetProgramiv(program, gl.LINK_STATUS, &ok)
	if ok == 0 {
		var size, l int32
		gl.GetProgramiv(program, gl.INFO_LOG_LENGTH, &size)
		if size > 0 {
			str := make([]byte, size+1)
			gl.GetProgramInfoLog(program, size, &l, &str[0])
			err = fmt.Errorf("Link error: %s", string(str[:l]))
		} else {
			err = fmt.Errorf("Unknown link error")
		}
		Logcat("GLES: " + err.Error())
		gl.DeleteProgram(program)
		return 0, err
	}

	Logcat("GLES: Link Successful!")
	return program, nil
}

// ------------------------------------------------------------------
// Texture_GLES32

// Tracks what's actually bound to a unit right now
// tex is used for wrapped textures (compared by identity); handle/target alone for raw GL handles
type boundTexture struct {
	tex    *Texture_GLES32
	handle uint32
	target uint32
}

// Binds only if it isn't already bound there, per the shared table
func (r *Renderer_GLES32) bindTextureToUnit(unit int32, target uint32, tex *Texture_GLES32, handle uint32) bool {
	var root *Texture_GLES32
	if tex != nil {
		handle = tex.handle
		root = tex.owner()
	}

	cur := &r.boundTex[unit]
	// Compare the owning texture so atlas sub-textures don't rebind the same atlas
	if cur.tex == root && cur.handle == handle && cur.target == target {
		return false
	}

	gl.ActiveTexture(gl.TEXTURE0 + uint32(unit))
	gl.BindTexture(target, handle)

	cur.tex = root
	cur.handle = handle
	cur.target = target
	return true
}

// Always rebinds. Used before any call that edits texture data since those act on whatever's active
func (r *Renderer_GLES32) bindTextureToUnitForced(unit int32, target uint32, tex *Texture_GLES32, handle uint32) {
	var root *Texture_GLES32
	if tex != nil {
		handle = tex.handle
		root = tex.owner()
	}

	gl.ActiveTexture(gl.TEXTURE0 + uint32(unit))
	gl.BindTexture(target, handle)

	cur := &r.boundTex[unit]
	cur.tex = root
	cur.handle = handle
	cur.target = target
}

type Texture_GLES32 struct {
	width  int32
	height int32
	depth  int32
	offset [2]int32
	uvst   [4]float32
	filter bool
	handle uint32 // GL side handle
	// Texture that owns the handle, for atlas sub-textures and palette slots. Nil when it owns it
	root *Texture_GLES32
}

// Returns the texture that owns the handle. Owners leave root nil, as pointing to themselves blocks the finalizer
func (t *Texture_GLES32) owner() *Texture_GLES32 {
	if t.root != nil {
		return t.root
	}
	return t
}

func (r *Renderer_GLES32) generateTexture(width, height, depth int32, filter bool) *Texture_GLES32 {
	tex := &Texture_GLES32{
		width:  width,
		height: height,
		depth:  depth,
		offset: [2]int32{0, 0},
		uvst:   [4]float32{0, 0, 1, 1},
		filter: filter,
		handle: r.textureNames.next(gl.GenTextures),
	}

	runtime.SetFinalizer(tex, func(t *Texture_GLES32) {
		queueRequiredTask(func() {
			gl.DeleteTextures(1, &t.handle)
		})
	})

	return tex
}

// Creates a generic texture
func (r *Renderer_GLES32) newTexture(width, height, depth int32, filter bool) (Texture, error) {
	t := r.generateTexture(width, height, depth, filter)

	return t, nil
}

func (r *Renderer_GLES32) newPaletteTexture(slot [2]uint32, offset [2]int32, uvst [4]float32) Texture {
	parent := (*(sys.palTexture.textures[slot[0]])).(*Texture_GLES32)
	t := &Texture_GLES32{width: 256, height: 1, depth: 32, offset: offset, uvst: uvst, handle: parent.handle, root: parent.owner()}
	runtime.SetFinalizer(t, func(t *Texture_GLES32) {
		queueRequiredTask(func() {
			sys.palTexture.emptySlot.PushFront(slot)
		})
	})
	return t
}

func (r *Renderer_GLES32) newSubTexture(tex Texture, width, height int32, uvst [4]float32) Texture {
	p := tex.(*Texture_GLES32)
	t := &Texture_GLES32{width: width, height: height, depth: p.depth, uvst: uvst, filter: p.filter, handle: p.handle, root: p.owner()}
	return t
}

func (r *Renderer_GLES32) newModelTexture(width, height, depth int32, filter bool) (Texture, error) {
	return r.newTexture(width, height, depth, filter)
}

func (r *Renderer_GLES32) newDataTexture(width, height int32) (Texture, error) {
	t := r.generateTexture(width, height, 32, false)

	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	return t, nil
}

func (r *Renderer_GLES32) newHDRTexture(width, height int32) (Texture, error) {
	t := r.generateTexture(width, height, 24, false)

	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.MIRRORED_REPEAT)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.MIRRORED_REPEAT)
	return t, nil
}

func (r *Renderer_GLES32) newCubeMapTexture(widthHeight int32, mipmap bool, lowestMipLevel int32) (Texture, error) {
	t := r.generateTexture(widthHeight, widthHeight, 24, false)

	r.bindTextureToUnitForced(0, gl.TEXTURE_CUBE_MAP, t, 0)
	for i := 0; i < 6; i++ {
		// https://stackoverflow.com/a/72244518 RGBA16F seems to work :), HALF_FLOAT is the type that gets us good results
		gl.TexImage2D(uint32(gl.TEXTURE_CUBE_MAP_POSITIVE_X+i), 0, gl.RGBA16F, widthHeight, widthHeight, 0, gl.RGBA, gl.HALF_FLOAT, nil)
	}

	if mipmap {
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR)
		gl.GenerateMipmap(gl.TEXTURE_CUBE_MAP)
	} else {
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_MIN_FILTER, gl.LINEAR)
	}

	gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_MAG_FILTER, gl.LINEAR)
	gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
	return t, nil
}

// Bind a texture and upload texel data to it
func (t *Texture_GLES32) SetData(data []byte) {
	var interp int32 = gl.NEAREST
	if t.filter {
		interp = gl.LINEAR
	}

	bits := Max(t.depth, 8)
	internalFormat := t.MapSizedInternalFormat(bits)
	uploadFormat := t.MapUploadFormat(bits)
	uploadType := t.MapUploadType(bits)

	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)

	if data != nil {
		gl.TexImage2D(gl.TEXTURE_2D, 0, int32(internalFormat), t.width, t.height, 0, uploadFormat, uploadType, unsafe.Pointer(&data[0]))
	} else {
		gl.TexImage2D(gl.TEXTURE_2D, 0, int32(internalFormat), t.width, t.height, 0, uploadFormat, uploadType, nil)
	}

	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, interp)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, interp)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
}

func (t *Texture_GLES32) SetSubData(data []byte) {
	t.SetSubData2(data, t.offset[0], t.offset[1], t.width, t.height, t.depth/8)
}

func (t *Texture_GLES32) SetSubData2(data []byte, x, y, width, height, stride int32) {
	var interp int32 = gl.NEAREST
	if t.filter {
		interp = gl.LINEAR
	}

	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)

	bits := Max(t.depth, 8)
	uploadFormat := t.MapUploadFormat(bits)
	uploadType := t.MapUploadType(bits)
	bytesPerPixel := t.depth / 8
	if bytesPerPixel < 1 {
		bytesPerPixel = 1
	}

	var rowLength int32 = 0
	if stride != width*bytesPerPixel {
		rowLength = stride / bytesPerPixel
	}

	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, rowLength)

	ptr := unsafe.Pointer(nil)
	if data != nil {
		ptr = unsafe.Pointer(&data[0])
	}

	if data != nil {
		gl.TexSubImage2D(gl.TEXTURE_2D, 0, x, y, width, height, uint32(uploadFormat), uploadType, ptr)
	} else {
		gl.TexSubImage2D(gl.TEXTURE_2D, 0, x, y, width, height, uint32(uploadFormat), uploadType, nil)
	}

	// Checking for GL errors makes the CPU wait for the GPU, so it only runs in debug mode
	if sys.cfg.Video.RendererDebugMode {
		if err := gl.GetError(); err != 0 {
			Logcat(fmt.Sprintf("GL ERROR in SetSubData: %v | w:%d h:%d s:%d", err, width, height, stride))
		}
	}

	if rowLength != 0 {
		gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	}

	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, interp)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, interp)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
}

func (t *Texture_GLES32) SetDataG(data []byte, mag, min, ws, wt TextureSamplingParam) {
	bits := Max(t.depth, 8)
	internalFormat := t.MapSizedInternalFormat(bits)
	uploadFormat := t.MapUploadFormat(bits)
	uploadType := t.MapUploadType(bits)

	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, int32(internalFormat), t.width, t.height, 0, uploadFormat, uploadType, unsafe.Pointer(&data[0]))
	gl.GenerateMipmap(gl.TEXTURE_2D)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, t.MapTextureSamplingParam(mag))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, t.MapTextureSamplingParam(min))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, t.MapTextureSamplingParam(ws))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, t.MapTextureSamplingParam(wt))
}

// Creates a texture for mipmap levels made on the CPU, see queueModelTextureUpload
func (t *Texture_GLES32) AllocMipmaps(levels int32, mag, min, ws, wt TextureSamplingParam) {
	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	// Fixed storage (part of GLES since 3.0)
	gl.TexStorage2D(gl.TEXTURE_2D, levels, t.MapSizedInternalFormat(Max(t.depth, 8)), t.width, t.height)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_BASE_LEVEL, 0)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAX_LEVEL, levels-1)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, t.MapTextureSamplingParam(mag))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, t.MapTextureSamplingParam(min))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, t.MapTextureSamplingParam(ws))
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, t.MapTextureSamplingParam(wt))
}

// Uploads some rows of one level of a texture made by AllocMipmaps
func (t *Texture_GLES32) SetMipmapRows(level, y, rows int32, px []byte) {
	bits := Max(t.depth, 8)
	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	// Through a pixel buffer, so the driver can convert the pixels on the GPU instead of on this thread
	if r.uploadBuffer == 0 {
		gl.GenBuffers(1, &r.uploadBuffer)
	}
	r.bindBuffer(gl.PIXEL_UNPACK_BUFFER, r.uploadBuffer)
	gl.BufferData(gl.PIXEL_UNPACK_BUFFER, len(px), unsafe.Pointer(&px[0]), gl.STREAM_DRAW)
	gl.TexSubImage2D(gl.TEXTURE_2D, level, 0, y, Max(1, t.width>>level), rows, t.MapUploadFormat(bits), t.MapUploadType(bits), nil)
	// Other uploads pass CPU pointers, which a bound pixel buffer would turn into offsets
	r.bindBuffer(gl.PIXEL_UNPACK_BUFFER, 0)
}

func (t *Texture_GLES32) MapTextureSamplingParam(i TextureSamplingParam) int32 {
	var SamplingParam = map[TextureSamplingParam]int32{
		TextureSamplingFilterNearest:              gl.NEAREST,
		TextureSamplingFilterLinear:               gl.LINEAR,
		TextureSamplingFilterNearestMipMapNearest: gl.NEAREST_MIPMAP_NEAREST,
		TextureSamplingFilterLinearMipMapNearest:  gl.LINEAR_MIPMAP_NEAREST,
		TextureSamplingFilterNearestMipMapLinear:  gl.NEAREST_MIPMAP_LINEAR,
		TextureSamplingFilterLinearMipMapLinear:   gl.LINEAR_MIPMAP_LINEAR,
		TextureSamplingWrapClampToEdge:            gl.CLAMP_TO_EDGE,
		TextureSamplingWrapMirroredRepeat:         gl.MIRRORED_REPEAT,
		TextureSamplingWrapRepeat:                 gl.REPEAT,
	}
	return SamplingParam[i]
}

// Creates an HDR texture without pixels, to be filled by SetPixelDataRows
func (t *Texture_GLES32) AllocPixelData() {
	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, t.width, t.height, 0, gl.RGBA, gl.FLOAT, nil)
}

// Uploads some rows of an HDR texture made by AllocPixelData
func (t *Texture_GLES32) SetPixelDataRows(y, rows int32, data []float32) {
	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexSubImage2D(gl.TEXTURE_2D, 0, 0, y, t.width, rows, gl.RGBA, gl.FLOAT, unsafe.Pointer(&data[0]))
}

func (t *Texture_GLES32) SetPixelData(data []float32) {
	r := gfx.(*Renderer_GLES32)
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, t, 0)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA32F, t.width, t.height, 0, gl.RGBA, gl.FLOAT, unsafe.Pointer(&data[0]))
}

func (t Texture_GLES32) CopyData(src *Texture) {
	r := gfx.(*Renderer_GLES32)

	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, 0) // Unbind whatever is currently bound
	srcES := (*src).(*Texture_GLES32)
	var fbo uint32
	gl.GenFramebuffers(1, &fbo)
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, fbo)
	gl.FramebufferTexture2D(gl.READ_FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, srcES.handle, 0)

	// t is a value receiver here, not the real *Texture_GLES32, so track by handle rather than identity
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, t.handle)

	// Copy the old texture data into the top-left of the new, larger texture
	gl.CopyTexSubImage2D(gl.TEXTURE_2D, 0, 0, 0, 0, 0, srcES.width, srcES.height)

	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, 0)
	gl.DeleteFramebuffers(1, &fbo)
}

/*
// Not called anywhere
func (t *Texture_GLES32) SetRGBPixelData(data []float32) {
	r := gfx.(*Renderer_GLES32)
	r.SetActiveTexture0() //gl.ActiveTexture(gl.TEXTURE0)

	gl.BindTexture(gl.TEXTURE_2D, t.handle)
	gl.PixelStorei(gl.UNPACK_ALIGNMENT, 1)
	gl.PixelStorei(gl.UNPACK_ROW_LENGTH, 0)
	gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGB32F, t.width, t.height, 0, gl.RGB, gl.FLOAT, unsafe.Pointer(&data[0]))
}
*/

// Return whether texture has a valid handle
func (t *Texture_GLES32) IsValid() bool {
	return t.width != 0 && t.height != 0 && t.handle != 0
}

func (t *Texture_GLES32) MarkNonSwappable() {
	// No-op: GLES32 renderer does not have VRAM swap-out
}

func (t *Texture_GLES32) GetWidth() int32 {
	return t.width
}

func (t *Texture_GLES32) GetHeight() int32 {
	return t.height
}

func (t *Texture_GLES32) GetUV() [4]float32 {
	return t.uvst
}

func (t *Texture_GLES32) GetFilter() bool {
	return t.filter
}

func (t *Texture_GLES32) MapUploadType(i int32) uint32 {
	switch i {
	case 96, 128:
		return gl.FLOAT
	default:
		return gl.UNSIGNED_BYTE
	}
}

func (t *Texture_GLES32) MapUploadFormat(i int32) uint32 {
	switch i {
	case 8:
		return gl.RED
	case 24:
		return gl.RGB
	case 32:
		return gl.RGBA
	case 96:
		return gl.RGB
	case 128:
		return gl.RGBA
	default:
		return gl.RGBA
	}
}

func (t *Texture_GLES32) MapSizedInternalFormat(i int32) uint32 {
	switch i {
	case 8:
		return gl.R8
	case 24:
		return gl.RGB8
	case 32:
		return gl.RGBA8
	case 96:
		return gl.RGB32F
	case 128:
		return gl.RGBA32F
	default:
		return gl.RGBA8
	}
}

// ------------------------------------------------------------------
// Renderer_GLES32

type Renderer_GLES32 struct {
	uploadBuffer uint32 // Pixel buffer for model texture uploads

	textureNames glTextureNames

	fbo         uint32
	fbo_texture uint32
	// Normal rendering
	rbo_depth uint32
	// MSAA rendering
	fbo_f         uint32
	fbo_f_texture *Texture_GLES32
	// Shadow Map
	fbo_shadow              uint32
	fbo_shadow_cube_texture uint32
	fbo_env                 uint32
	// Post-processing FBOs
	fbo_pp         []uint32
	fbo_pp_texture []uint32
	// Post-processing shaders
	postVertBuffer   uint32
	postShaderSelect []*ShaderProgram_GLES32
	// Custom shaders
	customShaders   map[uint32]*ShaderProgram_GLES32
	customShaderMap map[string]uint32
	nextShaderID    uint32
	currentProgram  *ShaderProgram_GLES32
	grabTexture     *Texture_GLES32
	// Shader and vertex data for primitive rendering
	spriteShader *ShaderProgram_GLES32
	vertexBuffer uint32
	// Shader and index data for 3D model rendering
	shadowMapShader         *ShaderProgram_GLES32
	modelShader             *ShaderProgram_GLES32
	panoramaToCubeMapShader *ShaderProgram_GLES32
	cubemapFilteringShader  *ShaderProgram_GLES32
	modelVertexBuffer       [2]uint32
	modelIndexBuffer        [2]uint32
	spriteVAO               uint32
	modelVAO                uint32
	modelEnvVAO             uint32
	postVAO                 uint32
	vertexScratch           []byte
	capturePBO              uint32 // For async screenshots
	capturePBOSize          int
	capturePending          bool

	enableModel  bool
	enableShadow bool
	GLES32State
}
type GLES32State struct {
	program             uint32
	depthTest           bool
	depthMask           bool
	invertFrontFace     bool
	doubleSided         bool
	blendEnabled        bool
	blendEquation       BlendEquation
	blendSrc            BlendFunc
	blendDst            BlendFunc
	scissorRect         [4]int32
	scissorEnabled      bool
	boundTex            []boundTexture // Caches texture units to what's actually bound there. Sized per GPU
	texCacheLastUsed    []uint64       // Sprite-only recency, for LRU eviction. Sized per GPU
	texCacheTimer       uint64         // Increments on every sprite texture access
	uniformICache       map[uint32]int32
	uniformF1Cache      map[uint32]float32
	uniformF2Cache      map[uint32][2]float32
	uniformF3Cache      map[uint32][3]float32
	uniformF4Cache      map[uint32][4]float32
	useUV               bool
	useNormal           bool
	useTangent          bool
	useVertColor        bool
	useJoint0           bool
	useJoint1           bool
	useOutlineAttribute bool
	boundBuffers        map[uint32]uint32
	currentVAO          uint32
}

func (r *Renderer_GLES32) GetName() string {
	return "OpenGL ES 3.2"
}

func (r *Renderer_GLES32) DebugInfo() string {
	return "" // No OOM tracking — GLES driver manages memory
}

// init 3D model shader
func (r *Renderer_GLES32) InitModelShader() error {
	var err error
	if r.enableShadow {
		r.modelShader, err = r.newShaderProgram(modelVertShader, "#define ENABLE_SHADOW\n"+modelFragShader, "", "Model Shader", false)
	} else {
		r.modelShader, err = r.newShaderProgram(modelVertShader, modelFragShader, "", "Model Shader", false)
	}
	if err != nil {
		return err
	}

	r.modelShader.RegisterAttributes("inVertexId", "position", "uv", "normalIn", "tangentIn", "vertColor", "joints_0", "joints_1", "weights_0", "weights_1", "outlineAttributeIn")

	r.modelShader.RegisterUniforms("model", "view", "projection", "normalMatrix", "unlit", "baseColorFactor", "add", "mult", "useTexture", "useNormalMap", "useMetallicRoughnessMap", "useEmissionMap", "neg", "gray", "hue", "scroll",
		"enableAlpha", "alphaThreshold", "numJoints", "morphTargetWeight", "morphTargetOffset", "morphTargetTextureDimension", "numTargets", "numVertices",
		"metallicRoughness", "ambientOcclusionStrength", "emission", "environmentIntensity", "mipCount", "meshOutline",
		"cameraPosition", "environmentRotation", "texTransform", "normalMapTransform", "metallicRoughnessMapTransform", "ambientOcclusionMapTransform", "emissionMapTransform",
		"lightMatrices[0]", "lightMatrices[1]", "lightMatrices[2]", "lightMatrices[3]",
		"lights[0].direction", "lights[0].range", "lights[0].color", "lights[0].intensity", "lights[0].position", "lights[0].innerConeCos", "lights[0].outerConeCos", "lights[0].type", "lights[0].shadowBias", "lights[0].shadowMapFar", "lights[0].shadowPCFStrength",
		"lights[1].direction", "lights[1].range", "lights[1].color", "lights[1].intensity", "lights[1].position", "lights[1].innerConeCos", "lights[1].outerConeCos", "lights[1].type", "lights[1].shadowBias", "lights[1].shadowMapFar", "lights[1].shadowPCFStrength",
		"lights[2].direction", "lights[2].range", "lights[2].color", "lights[2].intensity", "lights[2].position", "lights[2].innerConeCos", "lights[2].outerConeCos", "lights[2].type", "lights[2].shadowBias", "lights[2].shadowMapFar", "lights[2].shadowPCFStrength",
		"lights[3].direction", "lights[3].range", "lights[3].color", "lights[3].intensity", "lights[3].position", "lights[3].innerConeCos", "lights[3].outerConeCos", "lights[3].type", "lights[3].shadowBias", "lights[3].shadowMapFar", "lights[3].shadowPCFStrength",
	)
	r.modelShader.RegisterTextures(
		"tex", "morphTargetValues", "jointMatrices",
		"normalMap", "metallicRoughnessMap", "ambientOcclusionMap", "emissionMap",
		"lambertianEnvSampler", "GGXEnvSampler", "GGXLUT",
		"shadowCubeMap",
	)

	if r.enableShadow {
		r.shadowMapShader, err = r.newShaderProgram(shadowVertShader, shadowFragShader, shadowGeoShader, "Shadow Map Shader", false)
		if err != nil {
			return err
		}

		r.shadowMapShader.RegisterAttributes("vertexId", "position", "vertColor", "uv", "joints_0", "joints_1", "weights_0", "weights_1")

		r.shadowMapShader.RegisterUniforms("model", "lightMatrix",
			"lights[0].type", "lights[1].type", "lights[2].type", "lights[3].type", "lights[0].position", "lights[1].position", "lights[2].position", "lights[3].position",
			"lights[0].shadowMapFar", "lights[1].shadowMapFar", "lights[2].shadowMapFar", "lights[3].shadowMapFar", "lights[0].shadowPCFStrength", "lights[1].shadowPCFStrength",
			"lights[2].shadowPCFStrength", "lights[3].shadowPCFStrength", "numJoints", "morphTargetWeight", "morphTargetOffset", "morphTargetTextureDimension",
			"numTargets", "numVertices", "enableAlpha", "alphaThreshold", "baseColorFactor", "useTexture", "texTransform", "layerOffset", "lightIndex")
		// model.go sends these on every backend, but GLES uses lightMatrix instead
		// Registering them lets the setters skip them instead of crashing on an unknown name
		for i := 0; i < 24; i++ {
			r.shadowMapShader.RegisterUniforms(fmt.Sprintf("lightMatrices[%d]", i))
		}
		r.shadowMapShader.RegisterTextures("morphTargetValues", "jointMatrices", "tex")
	}

	r.panoramaToCubeMapShader, err = r.newShaderProgram(identVertShader, panoramaToCubeMapFragShader, "", "Panorama To Cubemap Shader", false)
	if err != nil {
		return err
	}
	r.panoramaToCubeMapShader.RegisterAttributes("VertCoord")
	r.panoramaToCubeMapShader.RegisterUniforms("currentFace")
	r.panoramaToCubeMapShader.RegisterTextures("panorama")

	r.cubemapFilteringShader, err = r.newShaderProgram(identVertShader, cubemapFilteringFragShader, "", "Cubemap Filtering Shader", false)
	if err != nil {
		return err
	}
	r.cubemapFilteringShader.RegisterAttributes("VertCoord")
	r.cubemapFilteringShader.RegisterUniforms("sampleCount", "distribution", "width", "currentFace", "roughness", "intensityScale", "isLUT")
	r.cubemapFilteringShader.RegisterTextures("cubeMap")

	// Configure modelEnvVAO
	r.bindVertexArray(r.modelEnvVAO)
	r.bindBuffer(gl.ARRAY_BUFFER, r.postVertBuffer)

	if loc, ok := r.cubemapFilteringShader.attributes["VertCoord"]; ok && loc >= 0 {
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointer(uint32(loc), 2, gl.FLOAT, false, 0, nil)
	}

	// Unbind for safety
	r.bindVertexArray(0)

	return nil
}

// Render initialization.
// Creates the default shaders, the framebuffer and enables MSAA.
func (r *Renderer_GLES32) Init() {
	chkEX(gl.Init(func(name string) unsafe.Pointer {
		return eglGetProcAddress(name)
	}), "OpenGL ES 3.2 is not available on this device.\n\nMissing function: ", true)
	if runtime.GOOS != "android" {
		LogMessage("Using OpenGL %v (%v)", gl.GoStr(gl.GetString(gl.VERSION)), gl.GoStr(gl.GetString(gl.RENDERER)))
	} else {
		Logcat(fmt.Sprintf("Using OpenGL %v (%v)", gl.GoStr(gl.GetString(gl.VERSION)), gl.GoStr(gl.GetString(gl.RENDERER))))
	}

	r.InitStateCache()

	r.customShaders = make(map[uint32]*ShaderProgram_GLES32)
	r.customShaderMap = make(map[string]uint32)
	r.nextShaderID = 1
	r.currentProgram = nil

	// Data buffers for rendering
	postVertData := f32.Bytes(binary.LittleEndian, -1, -1, 1, -1, -1, 1, 1, 1)

	r.enableModel = sys.cfg.Video.EnableModel
	r.enableShadow = sys.cfg.Video.EnableModelShadow

	// Generate VAO's
	gl.GenVertexArrays(1, &r.spriteVAO)
	gl.GenVertexArrays(1, &r.modelVAO)
	gl.GenVertexArrays(1, &r.modelEnvVAO)
	gl.GenVertexArrays(1, &r.postVAO)
	Logcat("GLES: Sprite, model and post VAO's generated")

	//Logcat("GLES: VAO Bound")

	// Generate buffers
	gl.GenBuffers(1, &r.vertexBuffer)
	Logcat("GLES: VertexBuffer Generated")

	gl.GenBuffers(1, &r.modelVertexBuffer[0])
	gl.GenBuffers(1, &r.modelVertexBuffer[1])
	Logcat("GLES: ModelVertexBuffers Generated")

	gl.GenBuffers(1, &r.modelIndexBuffer[0])
	gl.GenBuffers(1, &r.modelIndexBuffer[1])
	Logcat("GLES: ModelIndexBuffers Generated")

	gl.GenBuffers(1, &r.postVertBuffer)
	Logcat("GLES: PostVertBuffer Generated")

	// Pre-size to 64 bytes (one quad) so later uploads of the same size stay cheap
	r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)
	gl.BufferData(gl.ARRAY_BUFFER, 64, nil, gl.DYNAMIC_DRAW)
	r.vertexScratch = make([]byte, 64)

	// Initialize post-processing vertex buffer
	r.bindBuffer(gl.ARRAY_BUFFER, r.postVertBuffer)
	Logcat(fmt.Sprintf("GLES: Data Size: %d", len(postVertData)))

	if len(postVertData) > 0 {
		gl.BufferData(gl.ARRAY_BUFFER, len(postVertData), unsafe.Pointer(&postVertData[0]), gl.STATIC_DRAW)
		Logcat("GLES: PostVertBuffer Data Uploaded")
	} else {
		Logcat("GLES: ERROR - postVertData is empty!")
	}

	// Unbind for safety
	r.bindBuffer(gl.ARRAY_BUFFER, 0)

	// Sprite shader
	r.spriteShader, _ = r.newShaderProgram(vertShader, fragShader, "", "Main Shader", true)
	r.spriteShader.RegisterAttributes("position", "uv")
	r.spriteShader.RegisterUniforms("modelview", "projection", "x1x2x4x3",
		"alpha", "tint", "mask", "neg", "gray", "add", "mult", "isFlat", "isRgba", "isTrapez", "hue", "scroll", "supersample",
		"spriteUV", "palUV", "quad", "useQuad")
	r.spriteShader.RegisterTextures("pal", "tex")

	// Configure spriteVAO
	r.bindVertexArray(r.spriteVAO)
	r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)

	locPos := r.spriteShader.attributes["position"]
	gl.EnableVertexAttribArray(uint32(locPos))
	gl.VertexAttribPointerWithOffset(uint32(locPos), 2, gl.FLOAT, false, 16, 0)

	locUV := r.spriteShader.attributes["uv"]
	gl.EnableVertexAttribArray(uint32(locUV))
	gl.VertexAttribPointerWithOffset(uint32(locUV), 2, gl.FLOAT, false, 16, 8)

	// Unbind for safety
	r.bindVertexArray(0)

	if r.enableModel {
		if err := r.InitModelShader(); err != nil {
			r.enableModel = false
		}
	}

	// Compile post-processing shaders
	// Because we only have one VAO, the attributes will only be set in EndFrame()

	// Pre-allocate the shader slice to accommodate all external shaders plus the identity shader
	r.postShaderSelect = make([]*ShaderProgram_GLES32, len(sys.cfg.Video.ExternalShaders)+1)

	// Configure postVAO
	r.bindVertexArray(r.postVAO)
	r.bindBuffer(gl.ARRAY_BUFFER, r.postVertBuffer)

	// External Shaders
	for i := 0; i < len(sys.cfg.Video.ExternalShaders); i++ {
		r.postShaderSelect[i], _ = r.newShaderProgram(string(sys.externalShaders[0][i])+"\x00", string(sys.externalShaders[1][i])+"\x00",
			"", fmt.Sprintf("Postprocess Shader #%v", i), true)
		r.postShaderSelect[i].RegisterAttributes("VertCoord") // "TexCoord" was registered but never used
		r.postShaderSelect[i].RegisterUniforms("Texture_GLES32", "TextureSize", "CurrentTime")

		// Configure postVAO for this specific shader's attribute location
		if loc, ok := r.postShaderSelect[i].attributes["VertCoord"]; ok && loc >= 0 {
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointer(uint32(loc), 2, gl.FLOAT, false, 0, nil)
		}
	}

	// Identity shader (no post-processing). This should be the last one in modern OpenGL
	identShader, _ := r.newShaderProgram("#define OUTPUT_TRANSFORM\n"+identVertShader, identFragShader, "", "Identity Postprocess", true)
	identShader.RegisterAttributes("VertCoord")
	identShader.RegisterUniforms("OutputTransform")
	//identShader.RegisterUniforms("Texture_GLES32", "TextureSize", "CurrentTime") // None of these are used

	// Configure postVAO for the identity shader's attribute location
	if loc, ok := identShader.attributes["VertCoord"]; ok && loc >= 0 {
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointer(uint32(loc), 2, gl.FLOAT, false, 0, nil)
	}

	// It should be the last one in modern OpenGL
	r.postShaderSelect[len(r.postShaderSelect)-1] = identShader

	// Unbind for safety
	r.bindVertexArray(0)
	r.bindBuffer(gl.ARRAY_BUFFER, 0)

	grabTex, _ := r.newTexture(sys.renderTargetRect[2], sys.renderTargetRect[3], 32, true)
	r.grabTexture = grabTex.(*Texture_GLES32)
	gl.GenRenderbuffers(1, &r.rbo_depth)
	gl.GenFramebuffers(1, &r.fbo)
	r.fbo_pp = make([]uint32, 2)
	r.fbo_pp_texture = make([]uint32, 2)
	for i := range r.fbo_pp {
		gl.GenTextures(1, &r.fbo_pp_texture[i])
		r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, r.fbo_pp_texture[i])
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
		gl.GenFramebuffers(1, &r.fbo_pp[i])
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_pp[i])
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, r.fbo_pp_texture[i], 0)
	}
	width, height := sys.renderTargetRect[2], sys.renderTargetRect[3]
	if err := r.ResizeRenderTargets(width, height, sys.msaa); err != nil {
		if sys.msaa == 0 {
			chk(err)
		}
		LogMessage("OpenGL ES could not start with %dx MSAA: %v", sys.msaa, err)
		sys.msaa = 0
		chk(r.ResizeRenderTargets(width, height, 0))
		sys.cfg.SetValueUpdate("Video.MSAA", int32(0))
	}

	// create an FBO for our model stuff
	if r.enableModel {
		if r.enableShadow {
			// create FBO for shadow rendering
			gl.GenFramebuffers(1, &r.fbo_shadow)

			// create a single shadow cube texture (matching desktop now)
			gl.GenTextures(1, &r.fbo_shadow_cube_texture)

			// for i := 0; i < 4; i++ {
			r.bindTextureToUnitForced(0, gl.TEXTURE_CUBE_MAP_ARRAY, nil, r.fbo_shadow_cube_texture)

			gl.TexStorage3D(gl.TEXTURE_CUBE_MAP_ARRAY, 1, gl.DEPTH_COMPONENT24, 1024, 1024, 4*6)
			gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
			gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
			gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
			gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
			gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_WRAP_R, gl.CLAMP_TO_EDGE)

			// Unbind so it isn't bound as a texture while attached to the FBO
			r.bindTextureToUnitForced(0, gl.TEXTURE_CUBE_MAP_ARRAY, nil, 0)

			gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
			gl.FramebufferTexture(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, r.fbo_shadow_cube_texture, 0)
			bufs := []uint32{gl.NONE}
			gl.DrawBuffers(1, &bufs[0])
			gl.ReadBuffer(gl.NONE)
			if status := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); status != gl.FRAMEBUFFER_COMPLETE {
				Logcat(fmt.Sprintf("GLES shadow FBO init incomplete: 0x%X", status))
			}

			// Allocate depth storage for each face
			// for face := 0; face < 6; face++ {
			// 	gl.TexImage2D(
			// 		uint32(gl.TEXTURE_CUBE_MAP_POSITIVE_X)+uint32(face),
			// 		0,
			// 		gl.DEPTH_COMPONENT24,
			// 		1024, 1024,
			// 		0,
			// 		gl.DEPTH_COMPONENT,
			// 		gl.UNSIGNED_INT,
			// 		nil,
			// 	)
			// }

			// gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
			// gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
			// gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
			// gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
			// Note: GL_TEXTURE_WRAP_R can also be set if desired:
			// gl.TexParameteri(gl.TEXTURE_CUBE_MAP, gl.TEXTURE_WRAP_R, gl.CLAMP_TO_EDGE)
			// }

			// Create (empty) FBO. We'll attach the proper cube-face when rendering each face.
			// gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
			// Leave the depth attachment empty here — attach per-face with FramebufferTexture2D()
			// Restore default framebuffer binding
			// gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		}
		gl.GenFramebuffers(1, &r.fbo_env)
	}

	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
}

func (r *Renderer_GLES32) Close() {
	r.textureNames.release(gl.DeleteTextures)
}

// Reallocates the screen-sized render targets. Game textures, shaders and the GL context are kept.
func (r *Renderer_GLES32) ResizeRenderTargets(width, height, samples int32) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid rendering resolution %dx%d", width, height)
	}
	var maxSamples int32
	gl.GetIntegerv(gl.MAX_SAMPLES, &maxSamples)
	if samples > maxSamples {
		return fmt.Errorf("MSAA %d exceeds the device limit of %d", samples, maxSamples)
	}
	if samples < 0 || samples&(samples-1) != 0 || samples == 1 || samples > 32 {
		return fmt.Errorf("unsupported MSAA sample count %d", samples)
	}
	r.Await()
	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	// A GL texture cannot change between 2D and multisample targets, so the main color texture is recreated.
	if r.fbo_texture != 0 {
		gl.DeleteTextures(1, &r.fbo_texture)
	}
	gl.GenTextures(1, &r.fbo_texture)
	target := uint32(gl.TEXTURE_2D)
	if samples > 0 {
		target = gl.TEXTURE_2D_MULTISAMPLE
		r.bindTextureToUnitForced(0, target, nil, r.fbo_texture)
		gl.TexStorage2DMultisample(gl.TEXTURE_2D_MULTISAMPLE, samples, gl.RGBA8, width, height, true)
	} else {
		r.bindTextureToUnitForced(0, target, nil, r.fbo_texture)
		gl.TexParameteri(target, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
		gl.TexParameteri(target, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
		gl.TexParameteri(target, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(target, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
		gl.TexImage2D(target, 0, gl.RGBA, width, height, 0, gl.RGBA, gl.UNSIGNED_BYTE, nil)
	}
	r.bindTextureToUnitForced(0, target, nil, 0)

	// ES needs signed bytes for signed color. Some GPUs only render to unsigned color.
	format, pixelType := int32(gl.RGBA8), uint32(gl.UNSIGNED_BYTE)
	if sdl.GLExtensionSupported("GL_EXT_render_snorm") {
		format, pixelType = gl.RGBA8_SNORM, gl.BYTE
	}
	for i, t := range r.fbo_pp_texture {
		r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, t)
		gl.TexImage2D(gl.TEXTURE_2D, 0, format, width, height, 0, gl.RGBA, pixelType, nil)
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_pp[i])
		if status := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); status != gl.FRAMEBUFFER_COMPLETE {
			gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
			return fmt.Errorf("post-processing framebuffer incomplete: 0x%x", status)
		}
	}
	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, 0)

	gl.BindRenderbuffer(gl.RENDERBUFFER, r.rbo_depth)
	if samples > 0 {
		gl.RenderbufferStorageMultisample(gl.RENDERBUFFER, samples, gl.DEPTH_COMPONENT24, width, height)
	} else {
		gl.RenderbufferStorage(gl.RENDERBUFFER, gl.DEPTH_COMPONENT24, width, height)
	}
	gl.BindRenderbuffer(gl.RENDERBUFFER, 0)

	// Resize the grab texture in place; other code keeps a pointer to it.
	if r.grabTexture != nil {
		r.grabTexture.width, r.grabTexture.height = width, height
		r.grabTexture.SetData(nil)
		r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, 0)
	}
	if samples > 0 {
		if r.fbo_f_texture == nil {
			tex, err := r.newTexture(width, height, 32, false)
			if err != nil {
				return err
			}
			r.fbo_f_texture = tex.(*Texture_GLES32)
		}
		r.fbo_f_texture.width, r.fbo_f_texture.height = width, height
		r.fbo_f_texture.SetData(nil)
		r.bindTextureToUnitForced(0, gl.TEXTURE_2D, nil, 0)
		if r.fbo_f == 0 {
			gl.GenFramebuffers(1, &r.fbo_f)
		}
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_f)
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, r.fbo_f_texture.handle, 0)
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, target, r.fbo_texture, 0)
	gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.RENDERBUFFER, r.rbo_depth)
	if status := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); status != gl.FRAMEBUFFER_COMPLETE {
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
		return fmt.Errorf("framebuffer incomplete: 0x%x", status)
	}

	gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	return nil
}

// Replaces the post-processing shaders. Nothing changes if one fails to compile.
func (r *Renderer_GLES32) ReloadPostShaders(src [][][]byte) error {
	if len(src) != 2 || len(src[0]) != len(src[1]) {
		return fmt.Errorf("invalid post shader chain")
	}
	fresh := make([]*ShaderProgram_GLES32, 0, len(src[0])+1)
	cleanup := func() {
		for _, p := range fresh {
			gl.DeleteProgram(p.program)
		}
	}
	for i := range src[0] {
		p, err := r.newShaderProgram(string(src[0][i])+"\x00", string(src[1][i])+"\x00", "", fmt.Sprintf("Postprocess Shader #%d", i), false)
		if err != nil {
			cleanup()
			return fmt.Errorf("post shader %d: %w", i+1, err)
		}
		p.RegisterAttributes("VertCoord")
		p.RegisterUniforms("Texture_GLES32", "TextureSize", "CurrentTime")
		fresh = append(fresh, p)
	}
	// The identity shader stays as the last pass.
	identity := r.postShaderSelect[len(r.postShaderSelect)-1]
	r.bindVertexArray(r.postVAO)
	r.bindBuffer(gl.ARRAY_BUFFER, r.postVertBuffer)
	for _, p := range fresh {
		if loc := p.attributes["VertCoord"]; loc >= 0 {
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointer(uint32(loc), 2, gl.FLOAT, false, 0, nil)
		}
	}
	r.bindVertexArray(0)
	r.bindBuffer(gl.ARRAY_BUFFER, 0)
	for _, p := range r.postShaderSelect[:len(r.postShaderSelect)-1] {
		gl.DeleteProgram(p.program)
	}
	r.postShaderSelect = append(fresh, identity)
	// The cached program may have been deleted.
	r.currentProgram = nil
	r.ChangeProgram(0)
	return nil
}

// Turns 3D model and shadow rendering on or off. Loaded models are kept,
// shaders are only rebuilt when models get enabled or shadows change.
func (r *Renderer_GLES32) SetModelOptions(model, shadow bool) error {
	if !model {
		r.enableModel = false
		r.enableShadow = shadow
		return nil
	}
	if r.enableModel && r.modelShader != nil && r.enableShadow == shadow {
		return nil
	}
	oldModel, oldShadow := r.enableModel, r.enableShadow
	oldModelShader := r.modelShader
	oldShadowShader := r.shadowMapShader
	oldPanorama := r.panoramaToCubeMapShader
	oldFiltering := r.cubemapFilteringShader
	r.enableModel, r.enableShadow = true, shadow
	if err := r.InitModelShader(); err != nil {
		r.enableModel, r.enableShadow = oldModel, oldShadow
		r.modelShader, r.shadowMapShader = oldModelShader, oldShadowShader
		r.panoramaToCubeMapShader, r.cubemapFilteringShader = oldPanorama, oldFiltering
		return err
	}
	for _, p := range []*ShaderProgram_GLES32{oldModelShader, oldShadowShader, oldPanorama, oldFiltering} {
		if p != nil {
			gl.DeleteProgram(p.program)
		}
	}
	if !shadow {
		r.shadowMapShader = nil
	}
	r.ChangeProgram(0)
	if r.fbo_env == 0 {
		gl.GenFramebuffers(1, &r.fbo_env)
	}
	if shadow && r.fbo_shadow == 0 {
		gl.GenFramebuffers(1, &r.fbo_shadow)
		gl.GenTextures(1, &r.fbo_shadow_cube_texture)
		r.bindTextureToUnitForced(0, gl.TEXTURE_CUBE_MAP_ARRAY, nil, r.fbo_shadow_cube_texture)
		gl.TexStorage3D(gl.TEXTURE_CUBE_MAP_ARRAY, 1, gl.DEPTH_COMPONENT24, 1024, 1024, 4*6)
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
		gl.TexParameteri(gl.TEXTURE_CUBE_MAP_ARRAY, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
		gl.FramebufferTexture(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, r.fbo_shadow_cube_texture, 0)
		bufs := []uint32{gl.NONE}
		gl.DrawBuffers(1, &bufs[0])
		gl.ReadBuffer(gl.NONE)
		gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
	}
	return nil
}

func (r *Renderer_GLES32) InitStateCache() {
	// Match standard OpenGL hardware defaults
	r.program = 0
	r.depthTest = false
	r.depthMask = true
	r.doubleSided = true
	r.invertFrontFace = false
	r.blendEnabled = false
	r.scissorEnabled = false

	// Force hardware synchronization
	gl.UseProgram(0)
	gl.Disable(gl.DEPTH_TEST)
	gl.DepthMask(true)
	gl.Disable(gl.CULL_FACE)
	gl.FrontFace(gl.CCW)
	gl.Disable(gl.BLEND)
	gl.Disable(gl.SCISSOR_TEST)
	r.scissorRect = [4]int32{-1, -1, -1, -1} // Unknown, so the first EnableScissor sets it

	// Check hardware texture limit
	// TODO: Maybe clamp the result
	var maxTex int32
	gl.GetIntegerv(gl.MAX_TEXTURE_IMAGE_UNITS, &maxTex)

	//if r.debugMode {
	//	fmt.Printf("[GL Debug] GPU supports up to %d textures\n", maxTex)
	//}

	// Initialize texture cache
	r.boundTex = make([]boundTexture, maxTex)
	r.texCacheLastUsed = make([]uint64, maxTex)

	// Initialize uniform cache
	r.uniformICache = make(map[uint32]int32, 32)
	r.uniformF1Cache = make(map[uint32]float32, 32)
	r.uniformF2Cache = make(map[uint32][2]float32, 32)
	r.uniformF3Cache = make(map[uint32][3]float32, 32)
	r.uniformF4Cache = make(map[uint32][4]float32, 32)

	// Initialize bound buffer cache
	r.boundBuffers = make(map[uint32]uint32)
}

func (r *Renderer_GLES32) EnableDebug() {
	// Do nothing yet
}

func (r *Renderer_GLES32) IsModelEnabled() bool {
	return r.enableModel
}

func (r *Renderer_GLES32) IsShadowEnabled() bool {
	return r.enableShadow
}

func (r *Renderer_GLES32) BeginFrame(clearColor bool) {
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	viewport := sys.currentDrawViewport()
	r.SetViewport(viewport[0], viewport[1], viewport[2], viewport[3])
	r.DisableScissor()
	if clearColor {
		gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
	} else {
		gl.Clear(gl.DEPTH_BUFFER_BIT)
	}
}

func (r *Renderer_GLES32) EndFrame() {
	if len(r.fbo_pp) == 0 {
		return
	}

	x, y, width, height := int32(0), int32(0), int32(sys.renderTargetRect[2]), int32(sys.renderTargetRect[3])
	time := sdl.GetPerformanceCounter() // consistent time across all shaders

	r.DisableScissor()
	if sys.msaa > 0 {
		gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, r.fbo_f)
		gl.BindFramebuffer(gl.READ_FRAMEBUFFER, r.fbo)
		gl.BlitFramebuffer(x, y, width, height, x, y, width, height, gl.COLOR_BUFFER_BIT, gl.LINEAR)
	}

	var scaleMode int32 // GL enum
	if sys.cfg.Video.WindowScaleMode {
		scaleMode = gl.LINEAR
	} else {
		scaleMode = gl.NEAREST
	}

	// set the viewport to the unscaled bounds for post-processing
	gl.Viewport(x, y, width, height)
	// clear both of our post-processing FBOs to make sure
	// nothing's there. the output is set later
	for i := 0; i < 2; i++ {
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_pp[i])
		gl.Clear(gl.COLOR_BUFFER_BIT)
	}
	fbo_texture := r.fbo_texture
	if sys.msaa > 0 {
		fbo_texture = r.fbo_f_texture.handle
	}

	// Reset global state
	r.DisableBlending()
	r.SetDepthTest(false)
	r.SetDepthMask(false)

	for i := 0; i < len(r.postShaderSelect); i++ {
		postShader := r.postShaderSelect[i]

		// tell GL we want to use our shader program
		r.ChangeProgram(postShader.program)

		// tell GL to use our vertex array object
		// this'll be where our quad is stored
		r.bindVertexArray(r.postVAO)

		// this is here because it is undefined
		// behavior to write to the same FBO
		if i%2 == 0 {
			// ping! our first post-processing FBO is the output
			gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_pp[0])
			if i == 0 {
				// first pass, use fbo_texture
				r.bindTextureToUnit(0, gl.TEXTURE_2D, nil, fbo_texture)
			} else {
				// not the first pass, use the second post-processing FBO
				r.bindTextureToUnit(0, gl.TEXTURE_2D, nil, r.fbo_pp_texture[1])
			}
		} else {
			// pong! our second post-processing FBO is the output
			gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_pp[1])
			// our first post-processing FBO is the input
			r.bindTextureToUnit(0, gl.TEXTURE_2D, nil, r.fbo_pp_texture[0])
		}

		if i >= len(r.postShaderSelect)-1 {
			// this is the last shader,
			// so we ask GL to scale it and output it
			// to FB0, the default frame buffer that the user sees
			x, y, width, height := sys.window.GetScaledViewportSize()
			drawableWidth, drawableHeight := sys.window.GetDrawablePixelSize()
			gl.Viewport(0, 0, drawableWidth, drawableHeight)
			if drawableWidth > 0 && drawableHeight > 0 {
				dw, dh := float32(drawableWidth), float32(drawableHeight)
				r.SetUniformFSub(postShader.uniforms["OutputTransform"], width/dw, height/dh,
					(2*x+width)/dw-1, 1-(2*y+height)/dh)
			}
			gl.BindFramebuffer(gl.FRAMEBUFFER, 0)
			// clear FB0 just to make sure
			gl.Clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT)
			clip := sys.window.GetPresentationScissor()
			gl.Enable(gl.SCISSOR_TEST)
			gl.Scissor(clip[0], drawableHeight-clip[1]-clip[3], clip[2], clip[3])
			// Keep the scissor cache in sync, or the next frame may skip setting its own rect.
			r.scissorRect = [4]int32{clip[0], drawableHeight - clip[1] - clip[3], clip[2], clip[3]}
		}

		// set post-processing parameters
		if loc, ok := postShader.uniforms["Texture_GLES32"]; ok && loc >= 0 {
			r.SetUniformISub(loc, 0)
		}
		if loc, ok := postShader.uniforms["TextureSize"]; ok && loc >= 0 {
			r.SetUniformFSub(loc, float32(width), float32(height))
		}
		if loc, ok := postShader.uniforms["CurrentTime"]; ok && loc >= 0 {
			r.SetUniformFSub(loc, float32(time))
		}

		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, scaleMode)
		gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, scaleMode)

		// construct the quad and draw it
		gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	}
	// Turn off the clipping used for the final on-screen pass.
	gl.Disable(gl.SCISSOR_TEST)
}

func (r *Renderer_GLES32) Await() {
	gl.Finish()
}

func (r *Renderer_GLES32) MapBlendEquation(i BlendEquation) uint32 {
	var BlendEquationLUT = map[BlendEquation]uint32{
		BlendAdd:             gl.FUNC_ADD,
		BlendReverseSubtract: gl.FUNC_REVERSE_SUBTRACT,
	}
	return BlendEquationLUT[i]
}

func (r *Renderer_GLES32) MapBlendFunction(i BlendFunc) uint32 {
	var BlendFunctionLUT = map[BlendFunc]uint32{
		BlendOne:              gl.ONE,
		BlendZero:             gl.ZERO,
		BlendSrcAlpha:         gl.SRC_ALPHA,
		BlendOneMinusSrcAlpha: gl.ONE_MINUS_SRC_ALPHA,
		BlendDstColor:         gl.DST_COLOR,
		BlendOneMinusDstColor: gl.ONE_MINUS_DST_COLOR,
	}
	return BlendFunctionLUT[i]
}

func (r *Renderer_GLES32) MapPrimitiveMode(i PrimitiveMode) uint32 {
	var PrimitiveModeLUT = map[PrimitiveMode]uint32{
		LINES:          gl.LINES,
		LINE_LOOP:      gl.LINE_LOOP,
		LINE_STRIP:     gl.LINE_STRIP,
		TRIANGLES:      gl.TRIANGLES,
		TRIANGLE_STRIP: gl.TRIANGLE_STRIP,
		TRIANGLE_FAN:   gl.TRIANGLE_FAN,
	}
	return PrimitiveModeLUT[i]
}

func (r *Renderer_GLES32) SetDepthTest(depthTest bool) {
	if depthTest != r.depthTest {
		r.depthTest = depthTest
		if depthTest {
			gl.Enable(gl.DEPTH_TEST)
			gl.DepthFunc(gl.LESS)
		} else {
			gl.Disable(gl.DEPTH_TEST)
		}
	}
}

// Note: This one defaults to enable so we must sync the cache early
func (r *Renderer_GLES32) SetDepthMask(depthMask bool) {
	if depthMask != r.depthMask {
		r.depthMask = depthMask
		gl.DepthMask(depthMask)
	}
}

func (r *Renderer_GLES32) SetFrontFace(invertFrontFace bool) {
	if invertFrontFace != r.invertFrontFace {
		r.invertFrontFace = invertFrontFace
		if invertFrontFace {
			gl.FrontFace(gl.CW)
		} else {
			gl.FrontFace(gl.CCW)
		}
	}
}

func (r *Renderer_GLES32) SetCullFace(doubleSided bool) {
	if doubleSided != r.doubleSided {
		r.doubleSided = doubleSided
		if !doubleSided {
			gl.Enable(gl.CULL_FACE)
			gl.CullFace(gl.BACK)
		} else {
			gl.Disable(gl.CULL_FACE)
		}
	}
}

// This should be called instead of gl.UseProgram()
func (r *Renderer_GLES32) ChangeProgram(prog uint32) {
	// Program already in use
	if r.program == prog {
		return
	}

	// Lazy release of sprite pipeline
	// We can't tell if the next thing we will draw is also a sprite, so this prevents releasing the pipeline after every single sprite
	if r.program == r.spriteShader.program {
		r.ReleasePipeline()
	}

	// Same for TTF fonts
	if r.program == gfxFont.(*FontRenderer_GLES32).shaderProgram.program {
		gfxFont.(*FontRenderer_GLES32).ReleaseFontPipeline()
	}

	// Switch program
	gl.UseProgram(prog)
	r.program = prog

	// Reset the texture cache
	for i := range r.boundTex {
		r.boundTex[i] = boundTexture{}
		r.texCacheLastUsed[i] = 0
	}
	r.texCacheTimer = 1
}

func (r *Renderer_GLES32) EnableBlending(eq BlendEquation, src, dst BlendFunc) {
	if !r.blendEnabled {
		gl.Enable(gl.BLEND)
		r.blendEnabled = true
	}

	if eq != r.blendEquation {
		r.blendEquation = eq
		gl.BlendEquation(r.MapBlendEquation(eq))
	}

	if src != r.blendSrc || dst != r.blendDst {
		r.blendSrc = src
		r.blendDst = dst
		gl.BlendFunc(r.MapBlendFunction(src), r.MapBlendFunction(dst))
	}
}

func (r *Renderer_GLES32) DisableBlending() {
	if r.blendEnabled {
		gl.Disable(gl.BLEND)
		r.blendEnabled = false
		// Do not update blend equation cache because the hardware doesn't
	}
}

func (r *Renderer_GLES32) SetPipeline() {
	// Do nothing if we were already using the sprite shader
	if r.program == r.spriteShader.program {
		return
	}

	r.ChangeProgram(r.spriteShader.program)

	r.bindVertexArray(r.spriteVAO)
}

func (r *Renderer_GLES32) ReleasePipeline() {
	r.bindVertexArray(0)
	//r.DisableBlending()
}

func (r *Renderer_GLES32) prepareShadowMapPipeline(bufferIndex uint32) {
	// Unbind shadowCubeMap from modelShader's texture unit before rendering into it
	if unit, ok := r.modelShader.textures["shadowCubeMap"]; ok {
		r.bindTextureToUnitForced(int32(unit), gl.TEXTURE_CUBE_MAP_ARRAY, nil, 0)
	}
	r.ChangeProgram(r.shadowMapShader.program)

	r.bindVertexArray(r.modelVAO)
	// Reset optional vertex attributes so ReleaseModelPipeline() cannot leak
	// vertColor (1,1,1,1) into weights_0 / weights_1 when attribute indices collide
	if loc := r.shadowMapShader.attributes["uv"]; loc >= 0 {
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib2f(uint32(loc), 0, 0)
	}
	if loc := r.shadowMapShader.attributes["vertColor"]; loc >= 0 {
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 1, 1, 1, 1)
	}
	for _, name := range []string{"joints_0", "weights_0", "joints_1", "weights_1"} {
		if loc := r.shadowMapShader.attributes[name]; loc >= 0 {
			gl.DisableVertexAttribArray(uint32(loc))
			gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		}
	}
	r.useUV = false
	r.useJoint0 = false
	r.useJoint1 = false
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
	r.DisableScissor()
	gl.Viewport(0, 0, 1024, 1024)
	// Removed gl.Enable(gl.TEXTURE_2D) — not needed / invalid in GLES3 core

	// Set global state
	r.SetDepthTest(true)
	r.SetDepthMask(true)
	gl.ClearDepthf(1.0)
	if status := gl.CheckFramebufferStatus(gl.FRAMEBUFFER); status != gl.FRAMEBUFFER_COMPLETE {
		glErr := gl.GetError()
		Logcat(fmt.Sprintf("GLES shadow FBO: status=0x%X err=0x%X", status, glErr))
		return
	}
	gl.Clear(gl.DEPTH_BUFFER_BIT)
	r.DisableBlending()
	r.SetFrontFace(r.invertFrontFace)
	r.SetCullFace(r.doubleSided)

	r.bindBuffer(gl.ARRAY_BUFFER, r.modelVertexBuffer[bufferIndex])
	r.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.modelIndexBuffer[bufferIndex])

	// Don't attach a depth texture here: attach the specific cube-face with
	// SetShadowFrameCubeTexture(...) before rendering each face.
	// Clearing must be done after the correct face is attached.

	//r.SetActiveTexture0() // gl.ActiveTexture(gl.TEXTURE0)
}

func (r *Renderer_GLES32) setShadowMapPipeline(doubleSided, invertFrontFace, useUV, useNormal, useTangent, useVertColor, useJoint0, useJoint1 bool, numVertices, vertAttrOffset uint32) {
	r.SetFrontFace(invertFrontFace)
	r.SetCullFace(doubleSided)

	loc := r.shadowMapShader.attributes["vertexId"]
	gl.EnableVertexAttribArray(uint32(loc))
	gl.VertexAttribPointerWithOffset(uint32(loc), 1, gl.INT, false, 0, uintptr(vertAttrOffset))
	offset := vertAttrOffset + 4*numVertices

	loc = r.shadowMapShader.attributes["position"]
	gl.EnableVertexAttribArray(uint32(loc))
	gl.VertexAttribPointerWithOffset(uint32(loc), 3, gl.FLOAT, false, 0, uintptr(offset))
	offset += 12 * numVertices

	if useUV {
		r.useUV = true
		loc = r.shadowMapShader.attributes["uv"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 2, gl.FLOAT, false, 0, uintptr(offset))
		offset += 8 * numVertices
	} else if r.useUV {
		r.useUV = false
		loc = r.shadowMapShader.attributes["uv"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib2f(uint32(loc), 0, 0)
	}

	if useNormal {
		offset += 12 * numVertices
	}
	if useTangent {
		offset += 16 * numVertices
	}
	if useVertColor {
		loc = r.shadowMapShader.attributes["vertColor"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
	} else {
		loc = r.shadowMapShader.attributes["vertColor"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 1, 1, 1, 1)
	}
	if useJoint0 {
		r.useJoint0 = true
		loc = r.shadowMapShader.attributes["joints_0"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
		loc = r.shadowMapShader.attributes["weights_0"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
		if useJoint1 {
			r.useJoint1 = true
			loc = r.shadowMapShader.attributes["joints_1"]
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
			offset += 16 * numVertices
			loc = r.shadowMapShader.attributes["weights_1"]
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
			offset += 16 * numVertices
		} else if r.useJoint1 {
			r.useJoint1 = false
			loc = r.shadowMapShader.attributes["joints_1"]
			gl.DisableVertexAttribArray(uint32(loc))
			gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
			loc = r.shadowMapShader.attributes["weights_1"]
			gl.DisableVertexAttribArray(uint32(loc))
			gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		}
	} else if r.useJoint0 {
		r.useJoint0 = false
		r.useJoint1 = false
		loc = r.shadowMapShader.attributes["joints_0"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.shadowMapShader.attributes["weights_0"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.shadowMapShader.attributes["joints_1"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.shadowMapShader.attributes["weights_1"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	}
}

func (r *Renderer_GLES32) ReleaseShadowPipeline() {
	if e := gl.GetError(); e != gl.NO_ERROR {
		Logcat(fmt.Sprintf("GLES shadow pass error: 0x%X", e))
	}
	loc := r.shadowMapShader.attributes["vertexId"]
	gl.DisableVertexAttribArray(uint32(loc))
	loc = r.shadowMapShader.attributes["position"]
	gl.DisableVertexAttribArray(uint32(loc))
	loc = r.shadowMapShader.attributes["uv"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib2f(uint32(loc), 0, 0)
	loc = r.shadowMapShader.attributes["vertColor"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 1, 1, 1, 1)
	loc = r.shadowMapShader.attributes["joints_0"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.shadowMapShader.attributes["weights_0"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.shadowMapShader.attributes["joints_1"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.shadowMapShader.attributes["weights_1"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	//gl.Disable(gl.TEXTURE_2D)
	r.SetDepthMask(true)
	r.SetDepthTest(false)
	//gl.Disable(gl.CULL_FACE)
	r.SetCullFace(true)
	r.DisableBlending()
	r.useUV = false
	r.useJoint0 = false
	r.useJoint1 = false
}

func (r *Renderer_GLES32) prepareModelPipeline(bufferIndex uint32, env *Environment) {
	r.ChangeProgram(r.modelShader.program)

	r.bindVertexArray(r.modelVAO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)

	viewport := sys.currentDrawViewport()
	r.SetViewport(viewport[0], viewport[1], viewport[2], viewport[3])
	r.SetDepthMask(true)
	gl.Clear(gl.DEPTH_BUFFER_BIT)
	//gl.Enable(gl.TEXTURE_2D)
	// gl.Enable(gl.TEXTURE_CUBE_MAP) // not valid in GLES
	// Set global state
	r.EnableBlending(r.blendEquation, r.blendSrc, r.blendDst)
	r.SetDepthTest(true)
	r.SetFrontFace(r.invertFrontFace)
	r.SetCullFace(r.doubleSided)

	r.bindBuffer(gl.ARRAY_BUFFER, r.modelVertexBuffer[bufferIndex])
	r.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.modelIndexBuffer[bufferIndex])
	// Bind the 4 cube-map textures to the corresponding sampler uniforms/units
	if r.enableShadow {
		loc, unit := r.modelShader.uniforms["shadowCubeMap"], r.modelShader.textures["shadowCubeMap"]
		// fbo_shadow_cube_texture is a raw GL handle, not wrapped in a Texture_GLES32
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP_ARRAY, nil, r.fbo_shadow_cube_texture)
		gl.Uniform1i(loc, int32(unit))
		// for i := 0; i < 4; i++ {
		// 	name := fmt.Sprintf("shadowCubeMap%d", i)
		// 	loc := r.modelShader.uniforms[name]
		// 	unit := r.modelShader.textures[name] // texture unit assigned by RegisterTextures

		// 	gl.ActiveTexture(uint32(gl.TEXTURE0 + unit))
		// 	gl.BindTexture(gl.TEXTURE_CUBE_MAP, r.fbo_shadow_cube_textures[i])
		// 	gl.Uniform1i(loc, int32(unit))
		// }
	}
	if env != nil {
		loc, unit := r.modelShader.uniforms["lambertianEnvSampler"], r.modelShader.textures["lambertianEnvSampler"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, env.lambertianTexture.tex.(*Texture_GLES32), 0)
		gl.Uniform1i(loc, int32(unit))
		loc, unit = r.modelShader.uniforms["GGXEnvSampler"], r.modelShader.textures["GGXEnvSampler"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, env.GGXTexture.tex.(*Texture_GLES32), 0)
		gl.Uniform1i(loc, int32(unit))
		loc, unit = r.modelShader.uniforms["GGXLUT"], r.modelShader.textures["GGXLUT"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_2D, env.GGXLUT.tex.(*Texture_GLES32), 0)
		gl.Uniform1i(loc, int32(unit))

		loc = r.modelShader.uniforms["environmentIntensity"]
		gl.Uniform1f(loc, env.environmentIntensity)
		loc = r.modelShader.uniforms["mipCount"]
		gl.Uniform1i(loc, env.mipmapLevels)
		loc = r.modelShader.uniforms["environmentRotation"]
		rotationMatrix := mgl.Rotate3DX(math.Pi).Mul3(mgl.Rotate3DY(0.5 * math.Pi))
		rotationM := rotationMatrix[:]
		gl.UniformMatrix3fv(loc, 1, false, &rotationM[0])

	} else {
		loc, unit := r.modelShader.uniforms["lambertianEnvSampler"], r.modelShader.textures["lambertianEnvSampler"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, nil, 0)
		gl.Uniform1i(loc, int32(unit))
		loc, unit = r.modelShader.uniforms["GGXEnvSampler"], r.modelShader.textures["GGXEnvSampler"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, nil, 0)
		gl.Uniform1i(loc, int32(unit))
		loc, unit = r.modelShader.uniforms["GGXLUT"], r.modelShader.textures["GGXLUT"]
		r.bindTextureToUnit(int32(unit), gl.TEXTURE_2D, nil, 0)
		gl.Uniform1i(loc, int32(unit))
		loc = r.modelShader.uniforms["environmentIntensity"]
		gl.Uniform1f(loc, 0)
	}

	//r.SetActiveTexture0() // gl.ActiveTexture(gl.TEXTURE0)
}

func (r *Renderer_GLES32) SetModelPipeline(eq BlendEquation, src, dst BlendFunc, depthTest, depthMask, doubleSided, invertFrontFace,
	useUV, useNormal, useTangent, useVertColor, useJoint0, useJoint1, useOutlineAttribute bool, numVertices, vertAttrOffset uint32) {
	r.SetDepthTest(depthTest)
	r.SetDepthMask(depthMask)
	r.SetFrontFace(invertFrontFace)
	r.SetCullFace(doubleSided)
	r.EnableBlending(eq, src, dst)

	loc := r.modelShader.attributes["inVertexId"]
	gl.EnableVertexAttribArray(uint32(loc))
	gl.VertexAttribPointerWithOffset(uint32(loc), 1, gl.INT, false, 0, uintptr(vertAttrOffset))
	offset := vertAttrOffset + 4*numVertices

	loc = r.modelShader.attributes["position"]
	gl.EnableVertexAttribArray(uint32(loc))
	gl.VertexAttribPointerWithOffset(uint32(loc), 3, gl.FLOAT, false, 0, uintptr(offset))
	offset += 12 * numVertices

	if useUV {
		r.useUV = true
		loc = r.modelShader.attributes["uv"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 2, gl.FLOAT, false, 0, uintptr(offset))
		offset += 8 * numVertices
	} else if r.useUV {
		r.useUV = false
		loc = r.modelShader.attributes["uv"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib2f(uint32(loc), 0, 0)
	}

	if useNormal {
		r.useNormal = true
		loc = r.modelShader.attributes["normalIn"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 3, gl.FLOAT, false, 0, uintptr(offset))
		offset += 12 * numVertices
	} else if r.useNormal {
		r.useNormal = false
		loc = r.modelShader.attributes["normalIn"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib3f(uint32(loc), 0, 0, 0)
	}
	if useTangent {
		r.useTangent = true
		loc = r.modelShader.attributes["tangentIn"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
	} else if r.useTangent {
		r.useTangent = false
		loc = r.modelShader.attributes["tangentIn"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	}
	if useVertColor {
		r.useVertColor = true
		loc = r.modelShader.attributes["vertColor"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
	} else if r.useVertColor {
		r.useVertColor = false
		loc = r.modelShader.attributes["vertColor"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 1, 1, 1, 1)
	}
	if useJoint0 {
		r.useJoint0 = true
		loc = r.modelShader.attributes["joints_0"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
		loc = r.modelShader.attributes["weights_0"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
		if useJoint1 {
			r.useJoint1 = true
			loc = r.modelShader.attributes["joints_1"]
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
			offset += 16 * numVertices
			loc = r.modelShader.attributes["weights_1"]
			gl.EnableVertexAttribArray(uint32(loc))
			gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
			offset += 16 * numVertices
		} else if r.useJoint1 {
			r.useJoint1 = false
			loc = r.modelShader.attributes["joints_1"]
			gl.DisableVertexAttribArray(uint32(loc))
			gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
			loc = r.modelShader.attributes["weights_1"]
			gl.DisableVertexAttribArray(uint32(loc))
			gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		}
	} else if r.useJoint0 {
		r.useJoint0 = false
		r.useJoint1 = false
		loc = r.modelShader.attributes["joints_0"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.modelShader.attributes["weights_0"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.modelShader.attributes["joints_1"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
		loc = r.modelShader.attributes["weights_1"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	}
	if useOutlineAttribute {
		r.useOutlineAttribute = true
		loc = r.modelShader.attributes["outlineAttributeIn"]
		gl.EnableVertexAttribArray(uint32(loc))
		gl.VertexAttribPointerWithOffset(uint32(loc), 4, gl.FLOAT, false, 0, uintptr(offset))
		offset += 16 * numVertices
	} else if r.useOutlineAttribute {
		r.useOutlineAttribute = false
		loc = r.modelShader.attributes["outlineAttributeIn"]
		gl.DisableVertexAttribArray(uint32(loc))
		gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	}
}

func (r *Renderer_GLES32) SetMeshOutlinePipeline(invertFrontFace bool, meshOutline float32) {
	r.SetFrontFace(invertFrontFace)
	r.SetDepthTest(true)
	r.SetDepthMask(true)

	loc := r.modelShader.uniforms["meshOutline"]
	gl.Uniform1f(loc, meshOutline)
}

func (r *Renderer_GLES32) ReleaseModelPipeline() {
	loc := r.modelShader.attributes["inVertexId"]
	gl.DisableVertexAttribArray(uint32(loc))
	loc = r.modelShader.attributes["position"]
	gl.DisableVertexAttribArray(uint32(loc))
	loc = r.modelShader.attributes["uv"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib2f(uint32(loc), 0, 0)
	loc = r.modelShader.attributes["normalIn"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib3f(uint32(loc), 0, 0, 0)
	loc = r.modelShader.attributes["tangentIn"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.modelShader.attributes["vertColor"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 1, 1, 1, 1)
	loc = r.modelShader.attributes["joints_0"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.modelShader.attributes["weights_0"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.modelShader.attributes["joints_1"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.modelShader.attributes["weights_1"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	loc = r.modelShader.attributes["outlineAttributeIn"]
	gl.DisableVertexAttribArray(uint32(loc))
	gl.VertexAttrib4f(uint32(loc), 0, 0, 0, 0)
	//gl.Disable(gl.TEXTURE_2D)
	r.SetDepthMask(true)
	r.SetDepthTest(false)
	//gl.Disable(gl.CULL_FACE)
	r.SetCullFace(true)
	r.useUV = false
	r.useNormal = false
	r.useTangent = false
	r.useVertColor = false
	r.useJoint0 = false
	r.useJoint1 = false
	r.useOutlineAttribute = false
}

func (r *Renderer_GLES32) ReadPixels(data []uint8, width, height int) {
	// we defer the EndFrame(), SwapBuffers(), and BeginFrame() calls that were previously below now to
	// a single spot in order to prevent the blank screenshot bug on single digit FPS
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, 0)
	gl.ReadPixels(0, 0, int32(width), int32(height), gl.RGBA, gl.UNSIGNED_BYTE, unsafe.Pointer(&data[0]))
}

func (r *Renderer_GLES32) BeginScreenshot(width, height int) {
	if r.capturePBO == 0 {
		gl.GenBuffers(1, &r.capturePBO)
	}
	r.bindBuffer(gl.PIXEL_PACK_BUFFER, r.capturePBO)
	size := 4 * width * height
	if r.capturePBOSize != size {
		gl.BufferData(gl.PIXEL_PACK_BUFFER, size, nil, gl.STREAM_READ)
		r.capturePBOSize = size
	}
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, 0)
	// with a PBO bound, the last arg is an offset into the buffer, not a pointer
	gl.ReadPixels(0, 0, int32(width), int32(height), gl.RGBA, gl.UNSIGNED_BYTE, unsafe.Pointer(nil))
	r.bindBuffer(gl.PIXEL_PACK_BUFFER, 0)
	r.capturePending = true
}

func (r *Renderer_GLES32) FinishScreenshot(data []uint8, width, height int) bool {
	if !r.capturePending || len(data) < 4*width*height {
		return false
	}
	r.bindBuffer(gl.PIXEL_PACK_BUFFER, r.capturePBO)

	// This is invalid in GLES32
	//if p := gl.MapBuffer(gl.PIXEL_PACK_BUFFER, gl.READ_ONLY); p != nil {

	if p := gl.MapBufferRange(gl.PIXEL_PACK_BUFFER, 0, 4*width*height, gl.MAP_READ_BIT); p != nil {
		copy(data, (*[1 << 30]byte)(p)[:4*width*height])
		gl.UnmapBuffer(gl.PIXEL_PACK_BUFFER)
	}
	r.bindBuffer(gl.PIXEL_PACK_BUFFER, 0)
	r.capturePending = false
	return true
}

func (r *Renderer_GLES32) SetViewport(x, y, width, height int32) {
	gl.Viewport(x, sys.renderTargetRect[3]-(y+height), width, height)
}

func (r *Renderer_GLES32) EnableScissor(x, y, width, height int32) {
	rect := sys.viewportScissor([4]int32{x, y, width, height})
	x, y, width, height = rect[0], rect[1], rect[2], rect[3]
	// Flip Y to OpenGL convention
	realY := sys.renderTargetRect[3] - (y + height)

	if !r.scissorEnabled {
		gl.Enable(gl.SCISSOR_TEST)
		r.scissorEnabled = true
	}

	// The rect survives DisableScissor, so only set it when it changes
	rect = [4]int32{x, realY, width, height}
	if rect != r.scissorRect {
		gl.Scissor(x, realY, width, height)
		r.scissorRect = rect
	}
}

func (r *Renderer_GLES32) DisableScissor() {
	if r.scissorEnabled {
		gl.Disable(gl.SCISSOR_TEST)
		r.scissorEnabled = false
		// Do not zero r.scissorRect here because the hardware retains the last rect even when the test is off
	}
}

func (r *Renderer_GLES32) SetUniformISub(loc int32, val int32) {
	if loc < 0 {
		return
	}

	// Cached path for the sprite shader
	if r.program == r.spriteShader.program {
		key := (r.program << 16) | uint32(loc)
		if old, exists := r.uniformICache[key]; exists && old == val {
			return
		}
		r.uniformICache[key] = val
	}

	gl.Uniform1i(loc, val)
}

func (r *Renderer_GLES32) SetUniformFSub(loc int32, values ...float32) {
	if loc < 0 || len(values) == 0 {
		return
	}

	// Cached path for the sprite shader
	if r.program == r.spriteShader.program {
		key := (r.program << 16) | uint32(loc)

		switch len(values) {
		case 1:
			if old, exists := r.uniformF1Cache[key]; exists && old == values[0] {
				return
			}
			r.uniformF1Cache[key] = values[0]
		case 2:
			v2 := [2]float32{values[0], values[1]}
			if old, exists := r.uniformF2Cache[key]; exists && old == v2 {
				return
			}
			r.uniformF2Cache[key] = v2
		case 3:
			v3 := [3]float32{values[0], values[1], values[2]}
			if old, exists := r.uniformF3Cache[key]; exists && old == v3 {
				return
			}
			r.uniformF3Cache[key] = v3
		case 4:
			v4 := [4]float32{values[0], values[1], values[2], values[3]}
			if old, exists := r.uniformF4Cache[key]; exists && old == v4 {
				return
			}
			r.uniformF4Cache[key] = v4
		}
	}

	// Uncached path
	switch len(values) {
	case 1:
		gl.Uniform1f(loc, values[0])
	case 2:
		gl.Uniform2f(loc, values[0], values[1])
	case 3:
		gl.Uniform3f(loc, values[0], values[1], values[2])
	case 4:
		gl.Uniform4f(loc, values[0], values[1], values[2], values[3])
	}
}

func (r *Renderer_GLES32) SetUniformFvSub(loc int32, values []float32) {
	if loc < 0 || len(values) == 0 {
		return
	}

	switch len(values) {
	case 1, 2, 3, 4:
		r.SetUniformFSub(loc, values...)
	case 8:
		gl.Uniform4fv(loc, 2, &values[0])
	default:
		gl.Uniform1fv(loc, int32(len(values)), &values[0])
	}
}

func (r *Renderer_GLES32) uniformLoc(s *ShaderProgram_GLES32, name string) int32 {
	loc, ok := s.uniforms[name]
	if !ok {
		// Would otherwise write to location 0. Only engine code picks these names
		panic(fmt.Sprintf("Uniform '%s' not registered in %s", name, s.name))
	}
	return loc
}

func (r *Renderer_GLES32) SetUniformI(name string, val int) {
	loc := r.uniformLoc(r.currentProgram, name)
	r.SetUniformISub(loc, int32(val))
}

func (r *Renderer_GLES32) SetUniformF(name string, values ...float32) {
	loc := r.uniformLoc(r.currentProgram, name)
	r.SetUniformFSub(loc, values...)
}

func (r *Renderer_GLES32) SetUniformFv(name string, values []float32) {
	loc := r.uniformLoc(r.currentProgram, name)
	r.SetUniformFvSub(loc, values)
}

// Caching matrices is as expensive as direct function calls
func (r *Renderer_GLES32) SetUniformMatrix(name string, value []float32) {
	loc := r.uniformLoc(r.currentProgram, name)
	if loc >= 0 {
		gl.UniformMatrix4fv(loc, 1, false, &value[0])
	}
}

func (r *Renderer_GLES32) SetModelUniformI(name string, val int) {
	loc := r.uniformLoc(r.modelShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformISub(loc, int32(val))
}

func (r *Renderer_GLES32) SetModelUniformF(name string, values ...float32) {
	loc := r.uniformLoc(r.modelShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformFSub(loc, values...)
}

func (r *Renderer_GLES32) SetModelUniformFv(name string, values []float32) {
	loc := r.uniformLoc(r.modelShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformFvSub(loc, values)
}

func (r *Renderer_GLES32) SetModelUniformMatrix(name string, value []float32) {
	loc := r.uniformLoc(r.modelShader, name)
	if loc < 0 {
		return
	}
	gl.UniformMatrix4fv(loc, 1, false, &value[0])
}

func (r *Renderer_GLES32) SetModelUniformMatrix3(name string, value []float32) {
	loc := r.uniformLoc(r.modelShader, name)
	if loc < 0 {
		return
	}
	gl.UniformMatrix3fv(loc, 1, false, &value[0])
}

func (r *Renderer_GLES32) SetShadowMapUniformI(name string, val int) {
	loc := r.uniformLoc(r.shadowMapShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformISub(loc, int32(val))
}

func (r *Renderer_GLES32) SetShadowMapUniformF(name string, values ...float32) {
	loc := r.uniformLoc(r.shadowMapShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformFSub(loc, values...)
}

func (r *Renderer_GLES32) SetShadowMapUniformFv(name string, values []float32) {
	loc := r.uniformLoc(r.shadowMapShader, name)
	if loc < 0 {
		return
	}
	r.SetUniformFvSub(loc, values)
}

func (r *Renderer_GLES32) SetShadowMapUniformMatrix(name string, value []float32) {
	loc := r.uniformLoc(r.shadowMapShader, name)
	if loc < 0 {
		return
	}
	gl.UniformMatrix4fv(loc, 1, false, &value[0])
}

func (r *Renderer_GLES32) SetShadowMapUniformMatrix3(name string, value []float32) {
	loc := r.uniformLoc(r.shadowMapShader, name)
	if loc < 0 {
		return
	}
	gl.UniformMatrix3fv(loc, 1, false, &value[0])
}

/*
// Update: The cache now handles this safely
// Selects texture unit 0 as active and tells the cache it's dirty
// Prevents the sprite renderer from desyncing during texture maintenance
func (r *Renderer_GLES32) SetActiveTexture0() {
	gl.ActiveTexture(gl.TEXTURE0)

	if len(r.boundTex) > 0 {
		r.boundTex[0] = boundTexture{}
		r.texCacheLastUsed[0] = 0
	}
}
*/

// Checks what texture is bound where before wasting time rebinding them
// Every program skips redundant binds. Sprite shader also uses a LRU system that allows it to use all texture slots for caching
func (r *Renderer_GLES32) SetTextureSub(uMap map[string]int32, tMap map[string]int, name string, tex Texture) {
	t := tex.(*Texture_GLES32)
	loc, ok := uMap[name]
	if !ok {
		// Would otherwise write to location 0. Only engine code picks these names
		panic(fmt.Sprintf("Texture uniform '%s' not registered", name))
	}
	switch name {
	case "tex":
		if loc, ok := uMap["spriteUV"]; ok {
			gl.Uniform4f(loc, t.uvst[0], t.uvst[1], t.uvst[2], t.uvst[3])
		}
	case "pal":
		if loc, ok := uMap["palUV"]; ok {
			gl.Uniform4f(loc, t.uvst[0], t.uvst[1], t.uvst[2], t.uvst[3])
		}
	case "tex1":
		if loc, ok := uMap["tex1UV"]; ok {
			gl.Uniform4f(loc, t.uvst[0], t.uvst[1], t.uvst[2], t.uvst[3])
		}
	case "tex2":
		if loc, ok := uMap["tex2UV"]; ok {
			gl.Uniform4f(loc, t.uvst[0], t.uvst[1], t.uvst[2], t.uvst[3])
		}
	}

	// Cached path for the sprite shader
	// Note: The cache doesn't care if a texture is "tex" or "pal"
	if r.program == r.spriteShader.program {
		// Increment reference timer
		r.texCacheTimer++

		var oldestUnit int32 = 0
		var minTime uint64 = math.MaxUint64

		// Look for a hit or the oldest slot
		for i, bound := range r.boundTex {
			if bound.tex == t.owner() {
				r.texCacheLastUsed[i] = r.texCacheTimer
				r.SetUniformISub(loc, int32(i))
				return
			}

			// While searching, track the oldest slot in case we miss
			if r.texCacheLastUsed[i] < minTime {
				minTime = r.texCacheLastUsed[i]
				oldestUnit = int32(i)
			}
		}

		// Cache miss
		r.bindTextureToUnit(oldestUnit, gl.TEXTURE_2D, t, 0)
		r.texCacheLastUsed[oldestUnit] = r.texCacheTimer

		// Update uniform
		r.SetUniformISub(loc, oldestUnit)
		return
	}

	// Fixed unit (model, shadow map)
	// No LRU needed, but still skip a redundant rebind
	fixedUnit := uint32(tMap[name])
	if name == "shadowCubeMap" {
		r.bindTextureToUnit(int32(fixedUnit), gl.TEXTURE_CUBE_MAP_ARRAY, nil, r.fbo_shadow_cube_texture)
		r.SetUniformISub(loc, int32(fixedUnit))
		return
	}
	r.bindTextureToUnit(int32(fixedUnit), gl.TEXTURE_2D, t, 0)
	r.SetUniformISub(loc, int32(fixedUnit))
}

func (r *Renderer_GLES32) SetTexture(name string, tex Texture) {
	r.SetTextureSub(r.currentProgram.uniforms, r.currentProgram.textures, name, tex)
}

func (r *Renderer_GLES32) SetModelTexture(name string, tex Texture) {
	r.SetTextureSub(r.modelShader.uniforms, r.modelShader.textures, name, tex)
}

func (r *Renderer_GLES32) SetShadowMapTexture(name string, tex Texture) {
	r.SetTextureSub(r.shadowMapShader.uniforms, r.shadowMapShader.textures, name, tex)
}

func (r *Renderer_GLES32) SetShadowFrameTexture(i uint32) {
	// Backwards-compatible alias: treat i as combined index (light*6 + face)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
	gl.FramebufferTextureLayer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, r.fbo_shadow_cube_texture, 0, int32(i))
}

func (r *Renderer_GLES32) SetShadowFrameCubeTexture(i uint32) {
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)
	gl.FramebufferTextureLayer(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, r.fbo_shadow_cube_texture, 0, int32(i))
	// 	// Interpret i as a combined index: lightIndex = i / 6, faceIndex = i % 6
	// 	lightIndex := int(i / 6)
	// 	faceIndex := int(i % 6)

	// 	// clamp lightIndex to available range
	// 	if lightIndex < 0 {
	// 		lightIndex = 0
	// 	}
	// 	if lightIndex >= len(r.fbo_shadow_cube_textures) {
	// 		lightIndex = len(r.fbo_shadow_cube_textures) - 1
	// 	}
	// 	if faceIndex < 0 {
	// 		faceIndex = 0
	// 	}
	// 	if faceIndex > 5 {
	// 		faceIndex = 5
	// 	}

	// 	tex := r.fbo_shadow_cube_textures[lightIndex]

	// 	// Attach the requested face of the cube map as the framebuffer depth attachment.
	// 	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_shadow)

	// 	target := uint32(gl.TEXTURE_CUBE_MAP_POSITIVE_X) + uint32(faceIndex)
	// 	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, target, tex, 0)

	// 	// Make sure draw/read buffers are set appropriately (depth-only FBO)
	// 	bufs := []uint32{gl.NONE}
	// 	gl.DrawBuffers(1, &bufs[0])
	// 	gl.ReadBuffer(gl.NONE)

	// // Clear the depth buffer for this face before rendering
	// gl.Clear(gl.DEPTH_BUFFER_BIT)
}

func (r *Renderer_GLES32) SetVertexData(values ...float32) {
	// Vertices come from the buffer, not the quad uniform
	if r.currentProgram != nil {
		if loc, ok := r.currentProgram.uniforms["useQuad"]; ok {
			r.SetUniformISub(loc, 0)
		}
	}

	need := len(values) * 4

	// Adjust scratch buffer size if necessary
	if cap(r.vertexScratch) < need {
		r.vertexScratch = make([]byte, need)
	} else {
		r.vertexScratch = r.vertexScratch[:need]
	}

	// Write into scratch buffer
	for i, v := range values {
		binary.LittleEndian.PutUint32(r.vertexScratch[i*4:], math.Float32bits(v))
	}

	r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)

	// Upload the new data as a fresh buffer
	// So this draw doesn't overwrite vertices that earlier draws may still be reading
	if need > 0 {
		gl.BufferData(gl.ARRAY_BUFFER, need, unsafe.Pointer(&r.vertexScratch[0]), gl.DYNAMIC_DRAW)
	} else {
		gl.BufferData(gl.ARRAY_BUFFER, 0, nil, gl.DYNAMIC_DRAW)
	}
}

// Sends a single quad through uniforms to skip a vertex buffer upload per sprite
func (r *Renderer_GLES32) SetQuadVertices(v *[16]float32) {
	if loc, ok := r.currentProgram.uniforms["quad"]; ok && loc >= 0 {
		gl.Uniform4fv(loc, 4, &v[0])
	}
	if loc, ok := r.currentProgram.uniforms["useQuad"]; ok {
		r.SetUniformISub(loc, 1)
	}
}

func (r *Renderer_GLES32) SetModelVertexData(bufferIndex uint32, values []byte) {
	r.bindBuffer(gl.ARRAY_BUFFER, r.modelVertexBuffer[bufferIndex])
	gl.BufferData(gl.ARRAY_BUFFER, len(values), unsafe.Pointer(&values[0]), gl.STATIC_DRAW)
}

// Creates empty model buffers, to be filled by SetModelVertexDataRange and SetModelIndexDataRange
func (r *Renderer_GLES32) AllocModelBuffers(bufferIndex uint32, vertexBytes, indexBytes int) {
	r.bindBuffer(gl.ARRAY_BUFFER, r.modelVertexBuffer[bufferIndex])
	gl.BufferData(gl.ARRAY_BUFFER, vertexBytes, nil, gl.STATIC_DRAW)
	r.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.modelIndexBuffer[bufferIndex])
	gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, indexBytes, nil, gl.STATIC_DRAW)
}

func (r *Renderer_GLES32) SetModelVertexDataRange(bufferIndex uint32, offset int, data []byte) {
	r.bindBuffer(gl.ARRAY_BUFFER, r.modelVertexBuffer[bufferIndex])
	gl.BufferSubData(gl.ARRAY_BUFFER, offset, len(data), unsafe.Pointer(&data[0]))
}

func (r *Renderer_GLES32) SetModelIndexDataRange(bufferIndex uint32, offset int, data []byte) {
	r.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.modelIndexBuffer[bufferIndex])
	gl.BufferSubData(gl.ELEMENT_ARRAY_BUFFER, offset, len(data), unsafe.Pointer(&data[0]))
}

func (r *Renderer_GLES32) SetModelIndexData(bufferIndex uint32, values ...uint32) {
	data := new(bytes.Buffer)
	binary.Write(data, binary.LittleEndian, values)

	r.bindBuffer(gl.ELEMENT_ARRAY_BUFFER, r.modelIndexBuffer[bufferIndex])
	gl.BufferData(gl.ELEMENT_ARRAY_BUFFER, len(values)*4, unsafe.Pointer(&data.Bytes()[0]), gl.STATIC_DRAW)
}

func (r *Renderer_GLES32) RenderQuad() {
	gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
}

func (r *Renderer_GLES32) RenderQuadBatch(vertexCount int32) {
	gl.DrawArrays(gl.TRIANGLE_STRIP, 0, vertexCount)
}

func (r *Renderer_GLES32) RenderElements(mode PrimitiveMode, count, offset int) {
	gl.DrawElementsWithOffset(r.MapPrimitiveMode(mode), int32(count), gl.UNSIGNED_INT, uintptr(offset))
}

func (r *Renderer_GLES32) RenderShadowMapElements(mode PrimitiveMode, count, offset int) {
	r.RenderElements(mode, count, offset)
}

// Returns a function that restores the viewport, as tasks can run in the middle of a frame
func (r *Renderer_GLES32) keepViewport() func() {
	var viewport [4]int32
	gl.GetIntegerv(gl.VIEWPORT, &viewport[0])
	return func() { gl.Viewport(viewport[0], viewport[1], viewport[2], viewport[3]) }
}

func (r *Renderer_GLES32) RenderCubeMap(envTex Texture, cubeTex Texture) {
	defer r.keepViewport()()
	envTexture := envTex.(*Texture_GLES32)
	cubeTexture := cubeTex.(*Texture_GLES32)
	textureSize := cubeTexture.width

	r.ChangeProgram(r.panoramaToCubeMapShader.program)

	r.bindVertexArray(r.modelEnvVAO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_env)
	gl.Viewport(0, 0, textureSize, textureSize)

	// Already set up in the VAO
	//data := f32.Bytes(binary.LittleEndian, -1, -1, 1, -1, -1, 1, 1, 1)
	//r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)
	//gl.BufferData(gl.ARRAY_BUFFER, len(data), unsafe.Pointer(&data[0]), gl.STATIC_DRAW)

	loc, unit := r.panoramaToCubeMapShader.uniforms["panorama"], r.panoramaToCubeMapShader.textures["panorama"]
	r.bindTextureToUnit(int32(unit), gl.TEXTURE_2D, envTexture, 0)
	gl.Uniform1i(loc, int32(unit))

	for i := 0; i < 6; i++ {
		gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, uint32(gl.TEXTURE_CUBE_MAP_POSITIVE_X+i), cubeTexture.handle, 0)

		gl.Clear(gl.COLOR_BUFFER_BIT)
		loc := r.panoramaToCubeMapShader.uniforms["currentFace"]
		gl.Uniform1i(loc, int32(i))

		gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
	}

	r.bindVertexArray(0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	// GenerateMipmap needs the texture actually active; reuses the unit "panorama" just used.
	r.bindTextureToUnitForced(int32(unit), gl.TEXTURE_CUBE_MAP, cubeTexture, 0)
	gl.GenerateMipmap(gl.TEXTURE_CUBE_MAP)
}

func (r *Renderer_GLES32) RenderFilteredCubeMap(distribution int32, cubeTex Texture, filteredTex Texture, mipmapLevel, sampleCount int32, roughness float32) {
	for face := int32(0); face < 6; face++ {
		r.RenderFilteredCubeMapPart(distribution, cubeTex, filteredTex, mipmapLevel, sampleCount, roughness, face, 0, -1)
	}
}

// Filters one face of the cube map, or only some of its rows, so the work can be spread over several frames. Negative rows mean the whole face
func (r *Renderer_GLES32) RenderFilteredCubeMapPart(distribution int32, cubeTex Texture, filteredTex Texture, mipmapLevel, sampleCount int32, roughness float32, face, y, rows int32) {
	defer r.keepViewport()()
	cubeTexture := cubeTex.(*Texture_GLES32)
	filteredTexture := filteredTex.(*Texture_GLES32)
	textureSize := filteredTexture.width
	currentTextureSize := textureSize >> mipmapLevel

	r.ChangeProgram(r.cubemapFilteringShader.program)

	r.bindVertexArray(r.modelEnvVAO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_env)
	gl.Viewport(0, 0, currentTextureSize, currentTextureSize)

	// Already set up in the VAO
	//data := f32.Bytes(binary.LittleEndian, -1, -1, 1, -1, -1, 1, 1, 1)
	//r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)
	//gl.BufferData(gl.ARRAY_BUFFER, len(data), unsafe.Pointer(&data[0]), gl.STATIC_DRAW)

	loc, unit := r.cubemapFilteringShader.uniforms["cubeMap"], r.cubemapFilteringShader.textures["cubeMap"]
	r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, cubeTexture, 0)
	gl.Uniform1i(loc, int32(unit))
	loc = r.cubemapFilteringShader.uniforms["sampleCount"]
	gl.Uniform1i(loc, sampleCount)
	loc = r.cubemapFilteringShader.uniforms["distribution"]
	gl.Uniform1i(loc, distribution)
	loc = r.cubemapFilteringShader.uniforms["width"]
	gl.Uniform1i(loc, textureSize)
	loc = r.cubemapFilteringShader.uniforms["roughness"]
	gl.Uniform1f(loc, roughness)
	loc = r.cubemapFilteringShader.uniforms["intensityScale"]
	gl.Uniform1f(loc, 1)
	loc = r.cubemapFilteringShader.uniforms["isLUT"]
	gl.Uniform1i(loc, 0)

	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, uint32(gl.TEXTURE_CUBE_MAP_POSITIVE_X+face), filteredTexture.handle, mipmapLevel)
	loc = r.cubemapFilteringShader.uniforms["currentFace"]
	gl.Uniform1i(loc, face)
	r.drawEnvRows(currentTextureSize, y, rows)

	r.bindVertexArray(0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
}

func (r *Renderer_GLES32) RenderLUT(distribution int32, cubeTex Texture, lutTex Texture, sampleCount int32) {
	r.RenderLUTPart(distribution, cubeTex, lutTex, sampleCount, 0, -1)
}

// Renders some rows of the lookup texture. Negative rows mean all of it. The part at row 0 also allocates the texture
func (r *Renderer_GLES32) RenderLUTPart(distribution int32, cubeTex Texture, lutTex Texture, sampleCount, y, rows int32) {
	defer r.keepViewport()()
	cubeTexture := cubeTex.(*Texture_GLES32)
	lutTexture := lutTex.(*Texture_GLES32)
	textureSize := lutTexture.width

	r.ChangeProgram(r.cubemapFilteringShader.program)

	r.bindVertexArray(r.modelEnvVAO)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo_env)
	gl.Viewport(0, 0, textureSize, textureSize)

	// Already set up in the VAO
	//data := f32.Bytes(binary.LittleEndian, -1, -1, 1, -1, -1, 1, 1, 1)
	//r.bindBuffer(gl.ARRAY_BUFFER, r.vertexBuffer)
	//gl.BufferData(gl.ARRAY_BUFFER, len(data), unsafe.Pointer(&data[0]), gl.STATIC_DRAW)

	loc, unit := r.cubemapFilteringShader.uniforms["cubeMap"], r.cubemapFilteringShader.textures["cubeMap"]
	r.bindTextureToUnit(int32(unit), gl.TEXTURE_CUBE_MAP, cubeTexture, 0)
	gl.Uniform1i(loc, int32(unit))
	loc = r.cubemapFilteringShader.uniforms["sampleCount"]
	gl.Uniform1i(loc, sampleCount)
	loc = r.cubemapFilteringShader.uniforms["distribution"]
	gl.Uniform1i(loc, distribution)
	loc = r.cubemapFilteringShader.uniforms["width"]
	gl.Uniform1i(loc, textureSize)
	loc = r.cubemapFilteringShader.uniforms["roughness"]
	gl.Uniform1f(loc, 0)
	loc = r.cubemapFilteringShader.uniforms["intensityScale"]
	gl.Uniform1f(loc, 1)
	loc = r.cubemapFilteringShader.uniforms["currentFace"]
	gl.Uniform1i(loc, 0)
	loc = r.cubemapFilteringShader.uniforms["isLUT"]
	gl.Uniform1i(loc, 1)

	// Reuses the same unit as "cubeMap" but a different target
	// GL tracks those separately, so this doesn't disturb the cube map sampling used below
	r.bindTextureToUnitForced(int32(unit), gl.TEXTURE_2D, lutTexture, 0)
	if y == 0 {
		gl.TexImage2D(gl.TEXTURE_2D, 0, gl.RGBA16F, lutTexture.width, lutTexture.height, 0, gl.RGBA, gl.HALF_FLOAT, nil)
	}

	gl.FramebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, lutTexture.handle, 0)
	r.drawEnvRows(textureSize, y, rows)

	r.bindVertexArray(0)
	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
}

// Clears and draws the bound lighting target, limited to some rows when rows isn't negative
func (r *Renderer_GLES32) drawEnvRows(size, y, rows int32) {
	if rows >= 0 {
		// The scissor cache keeps tracking the normal drawing, so the state is put back afterwards
		gl.Enable(gl.SCISSOR_TEST)
		gl.Scissor(0, y, size, rows)
		defer func() {
			rect := r.scissorRect
			gl.Scissor(rect[0], rect[1], rect[2], rect[3])
			if !r.scissorEnabled {
				gl.Disable(gl.SCISSOR_TEST)
			}
		}()
	}
	gl.Clear(gl.COLOR_BUFFER_BIT)
	gl.DrawArrays(gl.TRIANGLE_STRIP, 0, 4)
}

func (r *Renderer_GLES32) PerspectiveProjectionMatrix(angle, aspect, near, far float32) mgl.Mat4 {
	return mgl.Perspective(angle, aspect, near, far)
}

func (r *Renderer_GLES32) OrthographicProjectionMatrix(left, right, bottom, top, near, far float32) mgl.Mat4 {
	ret := mgl.Ortho(left, right, bottom, top, near, far)
	return ret
}

func (r *Renderer_GLES32) NewWorkerThread() bool {
	return false
}

func (r *Renderer_GLES32) SetVSync(interval int) {
	sdl.GLSetSwapInterval(interval)
}

func (r *Renderer_GLES32) LoadCustomSpriteShader(shaderName string, shaderData []byte) uint32 {
	if id, ok := r.customShaderMap[shaderName]; ok {
		return id
	}

	fragSource := string(shaderData)

	shader, err := r.newShaderProgram(vertShader, fragSource, "", "Custom Shader: "+shaderName, false)
	if err != nil {
		Logcat(fmt.Sprintf("[GLES Error] Failed to compile custom shader %s: %v", shaderName, err))
		return 0
	}

	shader.custom = true
	shader.needsGrabPass = strings.Contains(fragSource, "bgl_RenderedTexture")

	shader.RegisterAttributes("position", "uv")
	shader.RegisterUniforms("modelview", "projection", "x1x2x4x3",
		"alpha", "tint", "mask", "neg", "gray", "add", "mult", "isFlat", "isRgba", "isTrapez", "hue", "scroll", "supersample",
		"spriteUV", "palUV", "tex1UV", "tex2UV", "quad", "useQuad",
		"iTime", "iResolution", "aspectRatio", "sTime", "param")
	shader.RegisterTextures("pal", "tex", "tex1", "tex2", "bgl_RenderedTexture")

	id := r.nextShaderID
	r.nextShaderID++
	r.customShaders[id] = shader
	r.customShaderMap[shaderName] = id

	sys.appendToConsole(fmt.Sprintf("Loaded Custom Shader: %s (ID: %d, NeedsGrabPass: %v)", shaderName, id, shader.needsGrabPass))
	return id
}

func (r *Renderer_GLES32) UnloadCustomSpriteShader(shaderName string) {
	if id, exists := r.customShaderMap[shaderName]; exists {
		if shader, hasProg := r.customShaders[id]; hasProg {
			gl.DeleteProgram(shader.program)
			delete(r.customShaders, id)
			if r.currentProgram == shader {
				r.currentProgram = nil
			}
		}
		delete(r.customShaderMap, shaderName)
		//Logcat(fmt.Sprintf("Unloaded Custom GLES Shader: %s", shaderName))
	}
}

func (r *Renderer_GLES32) SetSpritePipeline(shaderName string) {
	targetShader := r.spriteShader
	if shaderName != "" {
		if id, ok := r.customShaderMap[shaderName]; ok {
			if shader, ok := r.customShaders[id]; ok {
				targetShader = shader
			}
		}
	}

	if r.program != targetShader.program {
		r.currentProgram = targetShader
		r.ChangeProgram(targetShader.program)
		r.bindVertexArray(r.spriteVAO)
	}
}

// Uploads current param values to the shader's "uniform float param[16]"
func (r *Renderer_GLES32) SetCustomUniforms(params [16]float32) {
	if r.currentProgram == nil {
		return
	}
	if loc, ok := r.currentProgram.uniforms["param"]; ok && loc >= 0 {
		gl.Uniform1fv(loc, 16, &params[0])
	}
}

func (r *Renderer_GLES32) NeedsGrabPass() bool {
	if r.currentProgram != nil {
		return r.currentProgram.needsGrabPass
	}
	return false
}

func (r *Renderer_GLES32) ResolveBackBuffer() Texture {
	if sys.msaa > 0 {
		gl.BindFramebuffer(gl.READ_FRAMEBUFFER, r.fbo)
		gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, r.fbo_f)
		// Shaders can sample the background outside the current sprite's clip.
		if r.scissorEnabled {
			gl.Disable(gl.SCISSOR_TEST)
		}
		w, h := r.grabTexture.width, r.grabTexture.height
		gl.BlitFramebuffer(0, 0, w, h, 0, 0, w, h, gl.COLOR_BUFFER_BIT, gl.NEAREST)
		if r.scissorEnabled {
			gl.Enable(gl.SCISSOR_TEST)
		}
		gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
		return r.fbo_f_texture
	}

	r.bindTextureToUnitForced(0, gl.TEXTURE_2D, r.grabTexture, 0)

	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, r.fbo)
	gl.ReadBuffer(gl.COLOR_ATTACHMENT0)

	gl.CopyTexSubImage2D(gl.TEXTURE_2D, 0, 0, 0, 0, 0, r.grabTexture.width, r.grabTexture.height)

	gl.BindFramebuffer(gl.FRAMEBUFFER, r.fbo)
	return r.grabTexture
}

func (r *Renderer_GLES32) bindBuffer(target uint32, buffer uint32) {
	// Already bound. Skip
	if r.boundBuffers[target] == buffer {
		return
	}
	// Bind and update cache
	gl.BindBuffer(target, buffer)
	r.boundBuffers[target] = buffer
}

func (r *Renderer_GLES32) bindVertexArray(vao uint32) {
	if r.currentVAO == vao {
		return
	}
	gl.BindVertexArray(vao)
	r.currentVAO = vao
	// Invalidate buffer cache
	if r.boundBuffers != nil {
		delete(r.boundBuffers, gl.ELEMENT_ARRAY_BUFFER)
	}
}
