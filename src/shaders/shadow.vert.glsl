#if __VERSION__ >= 450
	// VULKAN PATH
	#define GS_IN(x) x
	#extension GL_ARB_shader_viewport_layer_array  : enable
	#define COMPAT_TEXTURE texture
	layout (constant_id = 0) const bool useJoint0 = false;
	layout (constant_id = 1) const bool useJoint1 = false;
	layout (constant_id = 2) const bool useVertColor = false;

	struct Light
	{
		vec3 direction;
		float range;

		vec3 color;
		float intensity;

		vec3 position;
		float innerConeCos;

		float outerConeCos;
		int type;

		float shadowBias;
		float shadowMapFar;

		float shadowPCFStrength;
		float _pad0;
		float _pad1;
		float _pad2;
	};
	layout(binding = 0) uniform UniformBufferObject0 {
		mat4 lightMatrices[24];
		Light lights[4];
		vec4 layers[6];
	};

	layout(binding = 2) uniform UniformBufferObject2 {
		vec4 morphTargetWeight[2];
		vec4 morphTargetOffset;
		int numJoints,numTargets,morphTargetTextureDimension;
	};

	layout(binding = 3) uniform sampler2D jointMatrices;
	layout(binding = 4) uniform sampler2D morphTargetValues;

	layout(push_constant, std430) uniform u {
		mat4 model;
		int numVertices;
	};

	//gl_VertexID is not available in 1.2
	layout(location = 0) in int vertexId;
	layout(location = 1) in vec3 position;
	layout(location = 2) in vec2 uv;
	layout(location = 3) in vec4 vertColor;
	layout(location = 4) in vec4 joints_0;
	layout(location = 5) in vec4 joints_1;
	layout(location = 6) in vec4 weights_0;
	layout(location = 7) in vec4 weights_1;

	layout(location = 0) out vec4 FragPos;
	layout(location = 1) out float vColor;
	layout(location = 2) out vec2 texcoord;
	layout(location = 3) out flat int lightIndex;

#else
	// OPENGL / GLES PATH
	#define COMPAT_VARYING out
	#define COMPAT_ATTRIBUTE in
	#define COMPAT_TEXTURE texture
	#ifdef GL_ES
		precision highp float;
		precision highp int;
		#define GS_IN(x) x##In
	#else
		#define GS_IN(x) x##In
	#endif

	uniform mat4 model;
	uniform mat4 lightMatrix;
	uniform sampler2D jointMatrices;
	uniform sampler2D morphTargetValues;
	uniform int morphTargetTextureDimension, numJoints, numTargets, numVertices;
	uniform vec4 morphTargetWeight[2];
	uniform vec4 morphTargetOffset;

	COMPAT_ATTRIBUTE float vertexId;
	COMPAT_ATTRIBUTE vec3 position;
	COMPAT_ATTRIBUTE vec4 vertColor;
	COMPAT_ATTRIBUTE vec2 uv;
	COMPAT_ATTRIBUTE vec4 joints_0;
	COMPAT_ATTRIBUTE vec4 joints_1;
	COMPAT_ATTRIBUTE vec4 weights_0;
	COMPAT_ATTRIBUTE vec4 weights_1;

	// GS_IN(name) causes issues on GLES for some reason, just use them as-is
	COMPAT_VARYING float vColorIn;
	COMPAT_VARYING vec2 texcoordIn;
	COMPAT_VARYING vec4 FragPosIn;
#endif


// Helper function to calculate skinning requirement
bool checkSkinning() {
	return numJoints > 0 && (weights_0.x + weights_0.y + weights_0.z + weights_0.w + weights_1.x + weights_1.y + weights_1.z + weights_1.w) > 0.0;
}

mat4 getMatrixFromTexture(float index){
	mat4 mat;
	mat[0] = COMPAT_TEXTURE(jointMatrices,vec2(0.5/6.0,(index+0.5)/float(numJoints)));
	mat[1] = COMPAT_TEXTURE(jointMatrices,vec2(1.5/6.0,(index+0.5)/float(numJoints)));
	mat[2] = COMPAT_TEXTURE(jointMatrices,vec2(2.5/6.0,(index+0.5)/float(numJoints)));
	mat[3] = vec4(0.0, 0.0, 0.0, 1.0);
	return transpose(mat);
}
mat4 getJointMatrix(){
	mat4 ret = mat4(0.0);
	ret += weights_0.x * getMatrixFromTexture(joints_0.x);
	ret += weights_0.y * getMatrixFromTexture(joints_0.y);
	ret += weights_0.z * getMatrixFromTexture(joints_0.z);
	ret += weights_0.w * getMatrixFromTexture(joints_0.w);
	
	// For GLES, check weights_1 manually to avoid undefined constants
	float w1sum = weights_1.x + weights_1.y + weights_1.z + weights_1.w;
	if(w1sum > 0.0) {
		ret += weights_1.x * getMatrixFromTexture(joints_1.x);
		ret += weights_1.y * getMatrixFromTexture(joints_1.y);
		ret += weights_1.z * getMatrixFromTexture(joints_1.z);
		ret += weights_1.w * getMatrixFromTexture(joints_1.w);
	}

	if(ret == mat4(0.0)){
		return mat4(1.0);
	}
	return ret;
}

void main() {
	#ifdef GL_ES
	texcoordIn = uv;
	#else
	GS_IN(texcoord) = uv;
	#endif
	#if __VERSION__ >= 450
		if(useVertColor) {
			vColor = vertColor.a;
		}else{
			vColor = 1.0;
		}
		bool skinning = useJoint0;
	#else
		#ifdef GL_ES
		vColorIn = vertColor.a;
		#else
		GS_IN(vColor) = vertColor.a;
		#endif
		bool skinning = checkSkinning();
	#endif
	vec4 pos = vec4(position, 1.0);
	if(morphTargetOffset[0] > 0.0){
		for(int idx = 0; idx < numTargets; ++idx)
		{
			float i = float(idx)*float(numVertices)+vertexId;
			vec2 xy = vec2((i+0.5)/float(morphTargetTextureDimension)-floor(i/float(morphTargetTextureDimension)),(floor(i/float(morphTargetTextureDimension))+0.5)/float(morphTargetTextureDimension));

			if(float(idx) < morphTargetOffset[0]){
				pos += morphTargetWeight[idx/4][idx%4] * COMPAT_TEXTURE(morphTargetValues,xy);
			}else if(float(idx) >= morphTargetOffset[2] && float(idx) < morphTargetOffset[3]){
				#ifdef GL_ES
				texcoordIn += morphTargetWeight[idx/4][idx%4] * vec2(COMPAT_TEXTURE(morphTargetValues,xy));
				#else
				GS_IN(texcoord) += morphTargetWeight[idx/4][idx%4] * vec2(COMPAT_TEXTURE(morphTargetValues,xy));
				#endif
			}
		}
	}
	if(skinning){
		mat4 jointMatrix = getJointMatrix();
		#ifdef GL_ES
		FragPosIn = model * jointMatrix * pos;
		#else
		GS_IN(FragPos) = model * jointMatrix * pos;
		#endif
	}else{
		#ifdef GL_ES
		FragPosIn = model * pos;
		#else
		GS_IN(FragPos) = model * pos;
		#endif
	}
	#if __VERSION__ >= 450
		gl_Layer = int(layers[gl_InstanceIndex/4][gl_InstanceIndex%4]);
		lightIndex = gl_Layer/6;
		gl_Position = lightMatrices[gl_Layer] * FragPos;
	#else
		// GLES PATH: Apply the light matrix and set the final gl_Position
		// We assume lightIndex is passed as a uniform for GLES
		#ifdef GL_ES
		gl_Position = lightMatrix * FragPosIn;
		#else
		gl_Position = lightMatrix * GS_IN(FragPos);
		#endif
	#endif
}
