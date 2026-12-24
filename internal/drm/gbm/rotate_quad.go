//go:build linux && !android && (amd64 || arm64 || loong64) && !mygo_drm

package gbm

import (
	"errors"
	"fmt"
	"unsafe"
)

// A turned display is drawn upright into a texture, which one quad then
// draws into the surface. Scissors and the backdrops of effects, which read
// the framebuffer, so work as on any other.

const rotateVertex = `#version 300 es
uniform vec4 uQuad[4]; // a corner's position and texture coordinate
out vec2 vUV;
void main() {
	vec4 q = uQuad[gl_VertexID];
	vUV = q.zw;
	gl_Position = vec4(q.xy, 0.0, 1.0);
}
`

const rotateFragment = `#version 300 es
precision highp float;
uniform sampler2D uTexture;
in vec2 vUV;
out vec4 color;
void main() { color = texture(uTexture, vUV); }
`

// logicalSize returns the size of the upright content of a panel.
func logicalSize(physW, physH, rot int) (int, int) {
	if rot == 90 || rot == 270 {
		return physH, physW
	}
	return physW, physH
}

// quad returns the corners of a strip filling the panel, each with its
// position in OpenGL's coordinates and the texture coordinate of the content
// shown there, turned rot degrees clockwise, as package drm turns frames
// drawn in memory.
func quad(rot int) (q [4][4]float32) {
	for i, n := range [4][2]float32{{0, 0}, {0, 1}, {1, 0}, {1, 1}} {
		x, y := n[0], n[1] // on the panel, from its top left
		u, v := x, y       // on the content
		switch rot {
		case 90:
			u, v = y, 1-x
		case 180:
			u, v = 1-x, 1-y
		case 270:
			u, v = 1-y, x
		}
		// A texture drawn into has its first row at the content's bottom.
		q[i] = [4]float32{2*x - 1, 1 - 2*y, u, 1 - v}
	}
	return q
}

// makeRotation makes the texture the content is drawn into and the program
// turning it.
func (p *presenter) makeRotation() error {
	l := p.lib
	l.genTextures(1, &p.texture)
	l.bindTexture(glTexture2D, p.texture)
	for _, param := range [][2]int32{
		{glTextureMinFilter, glNearest}, {glTextureMagFilter, glNearest},
		{glTextureWrapS, glClampToEdge}, {glTextureWrapT, glClampToEdge},
	} {
		l.texParameteri(glTexture2D, uint32(param[0]), param[1])
	}
	l.texImage2D(glTexture2D, 0, glRGBA8, int32(p.logicalW), int32(p.logicalH), 0, glRGBA, glUnsignedByte, nil)
	l.bindTexture(glTexture2D, 0)
	l.genFramebuffers(1, &p.framebufferObj)
	l.bindFramebuffer(glFramebuffer, p.framebufferObj)
	l.framebufferTexture2D(glFramebuffer, glColorAttachment0, glTexture2D, p.texture, 0)
	if status := l.checkFramebufferStatus(glFramebuffer); status != glFramebufferComplete {
		return fmt.Errorf("mygo: cannot draw into a %d×%d texture: %#x", p.logicalW, p.logicalH, status)
	}

	vs, err := p.compile(glVertexShader, rotateVertex)
	if err != nil {
		return err
	}
	defer l.deleteShader(vs)
	fs, err := p.compile(glFragmentShader, rotateFragment)
	if err != nil {
		return err
	}
	defer l.deleteShader(fs)
	p.prog = l.createProgram()
	l.attachShader(p.prog, vs)
	l.attachShader(p.prog, fs)
	l.linkProgram(p.prog)
	var ok int32
	if l.getProgramiv(p.prog, glLinkStatus, &ok); ok == 0 {
		return errors.New("mygo: cannot link the shader turning the display")
	}
	l.useProgram(p.prog)
	l.uniform1i(l.getUniformLocation(p.prog, "uTexture"), 0)
	q := quad(p.rot)
	l.uniform4fv(l.getUniformLocation(p.prog, "uQuad"), int32(len(q)), (*float32)(unsafe.Pointer(&q)))
	l.useProgram(0)
	return nil
}

func (p *presenter) compile(kind uint32, source string) (uint32, error) {
	l := p.lib
	s := l.createShader(kind)
	b := append([]byte(source), 0)
	src := &b[0]
	l.shaderSource(s, 1, &src, nil)
	l.compileShader(s)
	var ok int32
	if l.getShaderiv(s, glCompileStatus, &ok); ok == 0 {
		var log [1024]byte
		var n int32
		l.getShaderInfoLog(s, int32(len(log)), &n, &log[0])
		l.deleteShader(s)
		return 0, fmt.Errorf("mygo: cannot compile the shader turning the display: %s", log[:max(n, 0)])
	}
	return s, nil
}

// blit draws the content's texture into the surface, turned. The renderer
// leaves no program, vertex array or texture bound, and so does this.
func (p *presenter) blit() {
	l := p.lib
	l.bindFramebuffer(glFramebuffer, 0)
	l.viewport(0, 0, int32(p.w), int32(p.h))
	l.disable(glScissorTest)
	l.disable(glBlend)
	l.bindVertexArray(0)
	l.useProgram(p.prog)
	l.activeTexture(glTexture0)
	l.bindTexture(glTexture2D, p.texture)
	l.drawArrays(glTriangleStrip, 0, 4)
	l.bindTexture(glTexture2D, 0)
	l.useProgram(0)
}

// freeRotation deletes what makeRotation made, in the current context.
func (p *presenter) freeRotation() {
	if p.prog != 0 {
		p.lib.deleteProgram(p.prog)
	}
	if p.framebufferObj != 0 {
		p.lib.deleteFramebuffers(1, &p.framebufferObj)
	}
	if p.texture != 0 {
		p.lib.deleteTextures(1, &p.texture)
	}
	p.prog, p.framebufferObj, p.texture = 0, 0, 0
}
