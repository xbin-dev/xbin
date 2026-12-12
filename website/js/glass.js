// One full-screen triangle. The same fragment shader renders the stills and loops.
export const vertex = `#version 300 es
void main() {
  vec2 p = vec2((gl_VertexID << 1) & 2, gl_VertexID & 2);
  gl_Position = vec4(p*2.0-1.0, 0, 1);
}`;

export const fragment = `#version 300 es
precision highp float;
precision highp int;
uniform vec2 size;
uniform vec2 pointer;
uniform float time;
uniform int scene;
uniform sampler2D grain;
out vec4 fragColor;

const vec3 white = vec3(1);
// Two wavelength samples per output channel. The columns sample the
// long and short side of each response curve. Values below are optical
// densities, fitted to the brand colours, not measured glass spectra.
#define Bands mat2x3
const Bands clearLight = Bands(white,white);
const Bands gold    = Bands(vec3(.016,.65,5.75),vec3(.025,.088,4.7));
const Bands emerald = Bands(vec3(5.7,.45,3.8),vec3(3.35,.86,1.21));
const Bands pink    = Bands(vec3(.053,4.9,1.30),vec3(.64,4.15,2.52));
const Bands blue    = Bands(vec3(4.65,5.4,.043),vec3(6.,2.15,.22));
Bands throughGlass(Bands density, float lengthRatio) {
  return Bands(exp(-density[0]*lengthRatio),exp(-density[1]*lengthRatio));
}
Bands attenuate(Bands a, Bands b) {return matrixCompMult(a,b);}
vec3 rgb(Bands light) {return mix(light[0],light[1],.38);}

struct Piece {
  vec3 center;
  mat3 axes;
  vec3 halfSize;
  Bands density;
};
Piece pieces[4];
float px;
vec3 sun;
float detail;

float sat(float v) { return clamp(v,0.,1.); }
float cover(float d, float w) { return 1.-smoothstep(-w,w,d); }
float line(float d,float w) {return 1.-smoothstep(0.,w,abs(d));}
mat3 yaw(float a) {
  float c=cos(a), s=sin(a);
  return mat3(c,0,-s, 0,1,0, s,0,c);
}
mat3 pitch(float a) {
  float c=cos(a), s=sin(a);
  return mat3(1,0,0, 0,c,s, 0,-s,c);
}
void arrange() {
  float a = time;
  float sway = .095*sin(a)+.16*pointer.x;
  sun=normalize(vec3(1.29+.17*sin(a)+.21*pointer.x, 1.18+.12*pointer.y,.56+.108*cos(a)));
  if(scene==0) {
    // Four identical panes on parallel tracks. The only scale change
    // comes from perspective. Hangers follow each pane along its track.
    mat3 axes=yaw(.645);
    const vec3 halfSize=vec3(.99,1.55,.059);
    for(int i=0;i<4;i++) {
      float f=float(i);
      float phase=a+f*1.570796-.36;
      vec3 center=vec3(-2.21+1.07*f,halfSize.y+.36,-2.5+1.58*f);
      center+=axes[0]*(.236*sin(phase)+.076*pointer.x*cos(f*1.8));
      center.y+=.114*cos(phase)+.045*pointer.y*sin(f*1.8);
      pieces[i]=Piece(center,axes,halfSize,i==0?gold:i==1?emerald:i==2?pink:blue);
    }
  } else if (scene==1) {
    pieces[0]=Piece(vec3(-1.41+.30*cos(a),2.73+.24*sin(a),.71),
      yaw(.48+.42*sin(a)+sway)*pitch(.28),vec3(.62,.62,.06),gold);
    pieces[1]=Piece(vec3(-.86+.25*sin(a),1.33-.08*cos(a),1.85),
      yaw(-.61+.44*sin(a+.7)+sway)*pitch(-.16), vec3(.83,.83,.062),emerald);
    pieces[2]=Piece(vec3(-.16+.42*cos(a+1.6),2.335+.32*sin(a+.8),-1.73),
      yaw(.33+.47*sin(a)+sway)*pitch(-.18),vec3(1.24,1.24,.07),pink);
    pieces[3]=Piece(vec3(.85+.28*sin(a),1.77+.13*cos(a),.10),
      yaw(-.63+.39*sin(a-.3)+sway)*pitch(.22),vec3(1.72,1.72,.085),blue);
  } else {
    sun=normalize(vec3(1.36+.19*sin(a)+.23*pointer.x,1.54+.17*pointer.y,.52+.14*cos(a)));
    for(int i=0;i<4;i++) {
      float f=float(i);
      float w=.64*exp2(.4*f);
      pieces[i]=Piece(vec3(0,3.43-f*.955+.125*cos(a+f),0),
        yaw(.52*f+.4+.7*sin(a+f*.42)+pointer.x*.67)*pitch(1.570796),
        vec3(w,w,.082),i==0?gold:i==1?emerald:i==2?pink:blue);
    }
  }
}

// One high, sloped window, intersected in world space. A wall/floor
// junction maps to the very same point in the opening from either side.
float aperture(vec3 p, vec3 d, float blur) {
  float slope=d.x+d.y;
  if(slope<.01)return 0.;
  float t=(10.2-p.x-p.y)/slope;
  vec3 q=p+d*t;
  float u=q.x-.35*q.z;
  float v=q.z+.67*q.x;
  float w=blur+.0049*max(t,0.);
  float mask=cover(2.94-u,w)*cover(u-9.2,w)*cover(-.54-v,w)*cover(v-9.45,w);
  float ribs=cover(abs(u-3.54)-.037,w)+cover(abs(u-6.46)-.044,w)
             +cover(abs(v-.32)-.036,w);
  return mask*(1.-.94*sat(ribs))*step(0.,t);
}
float noiseAt(vec2 uv) {return textureLod(grain,uv,0.).x-.5;}
float stoneNoise(vec2 uv,float freq,float footprint) {
  float lod=max(0.,log2(512.*freq*footprint));
  return textureLod(grain,uv*freq,lod).x-.5;
}
float concrete(vec2 uv,bool floorPlane,float footprint) {
  float c=stoneNoise(uv,.008,footprint)*.07+stoneNoise(uv,.021,footprint)*.067+
    stoneNoise(uv,.076,footprint)*.089+stoneNoise(uv,.31,footprint)*.12+
    stoneNoise(uv,.74,footprint)*.13;
  vec2 scale=floorPlane?vec2(2.67,3.27):vec2(2.96,1.48);
  vec2 b=uv/scale;
  vec2 gap=(fract(b+.5)-.5)*scale;
  c+=noiseAt((floor(b)+.5)/512.)*(floorPlane?.016:.029);
  c-=.193*line(min(abs(gap.x),abs(gap.y)),.009+footprint);
  c+=.088*line(min(abs(gap.x-.008),abs(gap.y-.009)),.008+footprint);
  if(!floorPlane) {
    vec2 h=(fract(b*vec2(4,2))-.5)*.74;
    float d=length(h);
    c-=.61*cover(d-.015,.004+footprint);
    c+=.19*line(d-.018,.008+footprint)*clamp(h.y/.009,-1.,1.);
  }
  return c;
}
float shape(vec2 p,vec2 extent) {
  vec2 d=abs(p)-extent;
  return scene==1 ? length(p)-extent.x : max(d.x,d.y);
}
const float eta=.6667;
float fresnel(float cosine) {
  float f=1.-sat(cosine);
  return .04+.96*f*f*f*f*f;
}
// A pane absorbs according to the internal, refracted path length.
// The direction leaving two parallel faces is the incoming direction.
float internalCos(float cosine) {
  return sqrt(1.-eta*eta*(1.-cosine*cosine));
}
vec3 shiftRay(vec3 d,vec3 n,float thickness) {
  float c=abs(dot(d,n));
  vec3 inside=refract(d, dot(d,n)>0. ? -n:n,eta);
  return inside*(thickness/internalCos(c));
}
// Soft projection of a sheet. The angular width of a pencil of rays
// increases in local coordinates for a grazing intersection.
float project(Piece obj,vec3 p,vec3 d,float spread,out float t,out float distanceToEdge) {
  vec3 q=(p-obj.center)*obj.axes;
  vec3 v=d*obj.axes;
  float cosine=abs(v.z);
  if(cosine<.001) {t=-1.;distanceToEdge=50.;return 0.;}
  t=-q.z/v.z;
  distanceToEdge=shape(q.xy+t*v.xy,obj.halfSize.xy);
  float pen=(.005+spread*max(t,0.))/max(.085,cosine);
  return cover(distanceToEdge,pen)*smoothstep(.005,.05,t);
}

// Light through a series of filters is multiplied per wavelength. Only
// after the final filter is its spectrum reduced to three display channels.
Bands filteredRay(vec3 p,vec3 d,int skip,float spread) {
  Bands light=clearLight;
  for(int j=0;j<4;j++) {
    if(j==skip) continue;
    Piece o=pieces[j];
    float t,e;
    float k=project(o,p,d,spread,t,e);
    if(k>0.) {
      float c=abs(dot(d,o.axes[2]));
      Bands tr=throughGlass(o.density,1./internalCos(c));
      light=attenuate(light,clearLight*(1.-k)+tr*(k*(1.-fresnel(c))));
    }
  }
  return light;
}

// Trace from a diffuse receiver back towards the sun. A ray is moved
// sideways as it crosses each piece, so a second filter is sampled
// from the exit of the first and the window shadows shift with it.
Bands sunlight(vec3 p) {
  Bands beam=clearLight;
  int visited=0;
  float travelled=0.;
  for(int stepIndex=0;stepIndex<4;stepIndex++) {
    int id=-1;
    float nearest=100.,weight=0.;
    for(int i=0;i<4;i++) {
      if((visited & (1<<i))!=0)continue;
      Piece o=pieces[i];
      vec3 n=o.axes[2];
      float c=abs(dot(sun,n));
      if(c<.001)continue;
      float t=dot(o.center-p,n)/dot(sun,n);
      if(t<=0.||t>=nearest) continue;
      float w=(.008+.006*(t+travelled))/c;
      vec3 at=(p+t*sun-o.center)*o.axes;
      float border=shape(at.xy,o.halfSize.xy);
      if(border<w) {
        id=i;
        nearest=t;
        weight=cover(border,w);
      }
    }
    if(id<0)break;
    visited|=1<<id;
    Piece o=pieces[id];
    vec3 n=o.axes[2];
    float c=abs(dot(sun,n));
    float transmission=1.-fresnel(c);
    Bands tr=throughGlass(o.density,1./internalCos(c));
    beam=attenuate(beam,clearLight*(1.-weight)+tr*(weight*transmission*transmission));
    vec3 advance=shiftRay(sun,n,2.*o.halfSize.z);
    p+=sun*nearest+weight*(advance-dot(advance,sun)*sun);
    travelled+=nearest;
  }
  return beam*aperture(p-travelled*sun,sun,.011);
}
vec3 room(vec3 eye,vec3 ray,Bands view) {
  float tf=eye.y/max(.0001,-ray.y);
  float tw=(eye.z+3.45)/max(.0001,-ray.z);
  float tl=(eye.x+4.6)/max(.0001,-ray.x);
  float t=min(tf,min(tl,tw));
  vec3 p=eye+ray*t;
  bool ground=t==tf;
  bool side=t==tl;
  vec3 normal=ground?vec3(0,1,0):side?vec3(1,0,0):vec3(0,0,1);
  vec2 uv=ground?p.xz:(side?p.zy:p.xy);
  float footprint=px*clamp(t/8.6,.8,1.35)/max(.33,-dot(normal,ray));
  float material=concrete(uv+vec2(.52,0),ground,footprint);
  float joint=ground?min(p.z+3.45,p.x+4.6):min(p.y,side?p.z+3.45:p.x+4.6);
  float ao=1.-.24*exp(-joint*3.1)-.37*exp(-joint*65.);
  vec3 base=vec3(1.,.981,.955);
  float ambient=ground?.109-.009*p.z:side?.134:.19+.026*p.y+.006*p.x;
  float key=max(0.,dot(normal,sun));
  Bands direct=sunlight(p);
  vec3 bounce=vec3(0);
  vec3 reflectedSun=vec3(0);
  float occlusion=0.;
  vec3 mirror=white;
  for(int i=0;i<4;i++) {
    Piece o=pieces[i];
    vec3 n=o.axes[2];
    float c=abs(dot(sun,n));
    float path=1./internalCos(c);
    Bands tr=throughGlass(o.density,path);
    float q,edge;
    float f=fresnel(c);

    // Finite area bounce from each sunlit sheet and the patch of
    // concrete it illuminates. The solid angle falls away with distance.
    vec3 tint=rgb(tr);
    vec3 local=(p-o.center)*o.axes;
    vec3 delta=max(abs(local)-o.halfSize,vec3(0));
    if(scene==1)delta.xy=vec2(max(0.,length(local.xy)-o.halfSize.x),0.);
    float dist=length(delta);
    float area=o.halfSize.x*o.halfSize.y;
    float form=area/(area+1.5*dist*dist+.22);
    float facing=dot(normal,normalize(o.center-p));
    float light=aperture(o.center,sun,.96);
    float power=(.18+.43*light*c)*(.30+.70*max(0.,facing));
    occlusion+=.36*form+.22*exp(-dist*4.);
    bounce+=tint*form*power*(ground?.72:1.75);
    if(!ground) {
      // Low frequency colour returned by a nearby broad, sunlit patch.
      // Keep the yellow and green pools local rather than tinting the wall grey.
      vec3 endPoint=o.center-sun*min(o.center.y/sun.y,(o.center.z+3.45)/sun.z);
      vec3 d=(p-mix(o.center,endPoint,.6))*vec3(.85,.76,.56);
      bounce+=tint*exp(-dot(d,d)*.58)*(.29+.26*light)*c;
    }
    vec3 floorPatch=o.center-sun*(o.center.y/sun.y);
    vec3 v=floorPatch-p;
    float area2=area*c/sun.y;
    float falloff=area2/(.75+area2+dot(v,v));
    bounce+=tint*falloff*light*(ground?.29:.71*max(0.,dot(normal,normalize(v))));

    // The front reflection and the return off the dyed back
    // surface follow the law of reflection at the actual pane normal.
    vec3 from=reflect(sun,n);
    if(dot(normal,from)>0.) {
      float w=project(o,p,from,.011,q,edge);
      if(w>0.) {
        vec3 hit=p+q*from;
        reflectedSun+=w*aperture(hit,sun,.044)*dot(normal,from)*min(f,.22)
          *(.56+3.1*tint*tint)*rgb(filteredRay(hit,sun,i,.016));
      }
    }
    if(ground) {
      vec3 r=reflect(ray,normal);
      float m=project(o,p+normal*material*.13,r,.052,q,edge);
      mirror*=mix(white,tint,min(1.,m*1.01*exp(-.128*abs(q))));
    }
  }
  vec3 seen=rgb(view);
  vec3 diffuse=base*ambient*max(.17,1.-occlusion)+bounce;
  vec3 beam=rgb(attenuate(view,direct))*key*1.32*vec3(1.04,1.,.908);
  vec3 light=(diffuse*seen+beam+reflectedSun*seen)*ao;
  return light*mirror*(1.+material);
}

// Finite slabs and circular cylinders, in the local frame of each piece.
// Keep near misses for edge supersampling, even outside the silhouette.
struct Hit {
  float t;
  float rim;
  vec3 normal;
  bool face;
};
Hit intersect(Piece o,vec3 eye,vec3 ray) {
  vec3 p=(eye-o.center)*o.axes;
  vec3 d=ray*o.axes;
  vec3 h=o.halfSize;
  vec3 safe=mix(vec3(.000001),d,greaterThan(abs(d),vec3(.000001)));
  vec3 a=(-h-p)/safe,b=(h-p)/safe;
  vec3 lo=min(a,b),hi=max(a,b);
  float nearEdge=max(lo.x,lo.y),farEdge=min(hi.x,hi.y);
  Hit miss=Hit(1.e4,0.,vec3(0),false);
  if(scene==1) {
    float x=dot(p.xy,d.xy), y=max(.000001,dot(d.xy,d.xy));
    float disc=x*x-y*(dot(p.xy,p.xy)-h.x*h.x);
    if(disc<0.) {
      if(disc>-.04*y && -x/y>0.)detail=min(detail,-disc/y);
      return miss;
    }
    float w=sqrt(disc);
    nearEdge=(-x-w)/y;farEdge=(-x+w)/y;
  }
  float entry=max(nearEdge,lo.z);
  float exitT=min(farEdge,hi.z);
  if(exitT<.001 || entry<.001) return miss;
  if(entry>exitT) {
    vec3 at=p+d*clamp(nearEdge,lo.z,hi.z);
    detail=min(detail,abs(shape(at.xy,h.xy)));
    return miss;
  }
  vec3 at=p+d*entry;
  bool face=lo.z>=nearEdge;
  vec3 n=vec3(0,0,-sign(d.z));
  if(!face) n=scene==1?vec3(normalize(at.xy),0):
      lo.x>lo.y?vec3(-sign(d.x),0,0):vec3(0,-sign(d.y),0);
  float rim=face ? -shape(at.xy,h.xy) : h.z-abs(at.z);
  detail=min(detail,rim*max(.1,abs(d.z)));
  return Hit(entry,rim,o.axes*n,face);
}

// Both the pane face and its polished cut see the same window that
// projects onto the concrete. Neighbouring glass filters the reflection.
vec3 specular(vec3 p,vec3 r,int id,float roughness) {
  float window=aperture(p,r,.022+roughness);
  float disk=exp(-max(0.,1.-dot(sun,r))/(.00065+.017*roughness));
  vec3 sky=vec3(.84,.93,1.)*(.08+.085*max(0.,r.y));
  vec3 radiance=sky+window*(vec3(1.,.992,.976)*1.18+vec3(6.,5.6,4.9)*disk);
  return radiance*rgb(filteredRay(p,r,id,.009+roughness*.18));
}
vec3 glass(vec3 p,vec3 ray,Hit hit,int id,inout Bands path,out vec3 travel) {
  Piece o=pieces[id];
  float thickness=2.*o.halfSize.z;
  vec3 n=hit.normal;
  float c=abs(dot(ray,n));
  vec3 next=shiftRay(ray,n,thickness);
  float ratio=1./internalCos(c);
  float rear=-shape(((p+next-o.center)*o.axes).xy,o.halfSize.xy);
  detail=min(detail,abs(rear)*max(.12,c));
  vec3 r=reflect(ray,n);
  float f=fresnel(c);
  Bands tr=throughGlass(o.density,ratio);
  vec3 incident=rgb(path);
  vec3 tint=rgb(tr);
  vec3 reflected=specular(p,r,id,.014);
  vec3 result=incident*f*reflected;
  // The reflection off the back interface crosses this filter twice.
  result+=f*(1.-f)*(1.-f)*rgb(attenuate(path,attenuate(tr,tr)))*reflected;
  float sunCos=abs(dot(n,sun));
  float lit=aperture(p,sun,.026)*sunCos;
  vec3 key=lit*rgb(attenuate(path,filteredRay(p,sun,id,.008)));
  float band=hit.rim;
  float rim=cover(band-.008,.005+px*.32);
  if(!hit.face || rear<0.) {
    // Approximate the longer path of an internal reflection at the cut.
    vec3 local=(p-o.center)*o.axes;
    float w=hit.face?abs(rear)/thickness:local.z/thickness+.5;
    float gleam=line(w-.19,.095)+.6*line(w-.79,.078);
    float distanceRatio=2.2+.63*sin(6.283*w);
    result*=.49;
    result+=incident*reflected*(.017+.12*gleam);
    result+=key*(.015+.05*gleam);
    // In the horizontal stack the cuts also catch light from below.
    if(scene==2)result+=.048*tint*rgb(attenuate(path,filteredRay(p,-sun,id,.05)));
    path=attenuate(path,throughGlass(o.density,distanceRatio))*(.084+.40*gleam);
    travel=ray*thickness;
  } else {
    result+=key*(.038*tint+.008);
    path=attenuate(path,tr)*((1.-f)*(1.-f));
    travel=next;
    float backRim=cover(rear-.007,.005+px*.33);
    result+=incident*backRim*.026*lit;
    path*=1.-.62*backRim;
  }
  // Sunlight caught on the bevel. Widths are in scene units.
  float glint=line(band-.009,.005+px*.33);
  result=result*(1.-.46*rim)+key*(.43*glint+.05*rim)+incident*.036*glint;
  path*=1.-.63*rim;
  return result;
}

vec3 suspension(vec3 eye,vec3 ray,vec3 color) {
  for(int i=0;i<4;i++) {
    Piece o=pieces[i];
    for(int k=0;k<2;k++) {
      vec3 at=o.center+o.axes[0]*((float(k)-.5)*o.halfSize.x*1.55);
      float dx=dot(at.xz-eye.xz,normalize(vec2(ray.z,-ray.x)));
      float t=(at.z-eye.z)/ray.z;
      float dh=eye.y+ray.y*t-at.y-o.halfSize.y;
      float aa=max(.0003,px*t/8.6);
      float cap=cover(abs(dh-.023)-.032,aa*.6);
      float width=.0024+.015*cap;
      float coverage=max(0.,min(dx+aa*.5,width)-max(dx-aa*.5,-width))/aa;
      if(coverage>0. && dh>-.006-aa) {
        vec3 light=rgb(filteredRay(eye+t*ray,-ray,i,.005));
        vec3 wire=light*(.038+.53*line(dx+.004,.006+aa)*cap);
        color=mix(color,wire,coverage*cover(-dh-.006,aa));
      }
    }
  }
  return color;
}

vec3 trace(vec3 eye,vec3 ray) {
  Bands path=clearLight;
  vec3 sum=vec3(0);
  vec3 original=eye;
  int visited=0;
  for(int pass=0;pass<4;pass++) {
    int id=-1;
    Hit best=Hit(1.e4,0.,vec3(0),false);
    for(int i=0;i<4;i++) {
      if((visited & (1<<i))!=0)continue;
      Hit hit=intersect(pieces[i],eye,ray);
      if(hit.t<best.t) {id=i;best=hit;}
    }
    if(id<0)break;
    visited|=1<<id;
    vec3 p=eye+best.t*ray;
    vec3 travel;
    sum+=glass(p,ray,best,id,path,travel);
    eye=p+travel+.0001*ray;
  }
  vec3 surface=room(eye,ray,path);
  if(scene==0)surface=suspension(original,ray,surface);
  return sum+surface;
}

void main(){
  float span=min(size.x,size.y);
  px=5.8/span;
  arrange();
  // Keep the eye level and stationary in Cascade, including on pointer input.
  vec3 target=vec3(0,1.77,0);
  mat3 camera=mat3(1.);
  float zoom=.36;
  if(scene!=0) {
    float theta=.14*pointer.x+.065*sin(time+.4);
    float tilt;
    if(scene==1){target.y=1.8;tilt=.296+.076*pointer.y;zoom=.364;}
    else {target.y=1.83;tilt=.57+.073*pointer.y;zoom=.344;theta+=.24;}
    camera=yaw(theta)*pitch(-tilt);
  }
  vec3 origin=target+camera[2]*8.6;
  vec2 uv=gl_FragCoord.xy-size*.5;
  float stepSize=zoom*2./span;
  detail=1.e4;
  vec3 color=trace(origin,camera*normalize(vec3(uv*stepSize,-1)));
  vec3 diff=fwidth(color);
  if(detail<px*2.7 || max(diff.x,max(diff.y,diff.z))>.19) {
    // Four rotated subpixel positions, resolved in linear light.
    vec2 shift=vec2(-.375,.125);
    color=vec3(0.);
    for(int k=0;k<4;k++) {
      color+=trace(origin,camera*normalize(vec3((uv+shift)*stepSize,-1)))*.25;
      shift=vec2(-shift.y,shift.x);
    }
  }
  color=pow(max(color,vec3(0.)),vec3(1./2.2));
  color=clamp(1.07*color-.054,0.,1.);
  color+=noiseAt(gl_FragCoord.xy/512.)*.015;
  fragColor=vec4(color,1.);
}`;
