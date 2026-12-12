// Orthographic local coordinates for the four pieces. A single full-screen
// triangle covers the room, the glass and its reflections.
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
const vec3 gold = vec3(1.0, .785, .029);
const vec3 emerald = vec3(.012, .748, .45);
const vec3 pink = vec3(.966, .021, .44);
const vec3 blue = vec3(.014, .19, .925);
struct Piece {
  vec3 center;
  mat3 axes;
  vec3 halfSize;
  vec3 tint;
};
Piece pieces[4];
float px;
vec3 sun;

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
  float sway = .12*sin(a)+.21*pointer.x;
  sun=normalize(vec3(.87+.24*sin(a)+.43*pointer.x, 1.24+.27*pointer.y,-.92+.19*cos(a)));
  if(scene==0) {
    for(int i=0;i<4;i++) {
      float f=float(i);
      float h=.77*exp2(.448*f);
      float wave=sin(a+f*1.53);
      float angle=-.405-.052*f+.27*wave+sway;
      pieces[i]=Piece(vec3(-1.91+.975*f, h+.235+.146*wave, -1.18+.722*f),
        yaw(angle), vec3(.68*h,h,.046), i==0?gold:i==1?emerald:i==2?pink:blue);
    }
  } else if (scene==1) {
    pieces[0]=Piece(vec3(-1.34+.31*cos(a),2.69+.24*sin(a),.7),
      yaw(.48+.42*sin(a)+sway)*pitch(.28),vec3(.62,.62,.06),gold);
    pieces[1]=Piece(vec3(-.86+.25*sin(a),1.33-.08*cos(a),1.22),
      yaw(-.6+.5*sin(a+.7)+sway)*pitch(-.16), vec3(.88,.88,.062),emerald);
    pieces[2]=Piece(vec3(-.16+.42*cos(a+1.6),2.335+.32*sin(a+.8),-1.08),
      yaw(.33+.47*sin(a)+sway)*pitch(-.18),vec3(1.24,1.24,.07),pink);
    pieces[3]=Piece(vec3(.85+.28*sin(a),1.77+.13*cos(a),.56),
      yaw(-.66+.48*sin(a-.3)+sway)*pitch(.22),vec3(1.63,1.63,.085),blue);
  } else {
    sun=normalize(vec3(.82+.21*sin(a)+.33*pointer.x,1.75+.28*pointer.y,-.89));
    for(int i=0;i<4;i++) {
      float f=float(i);
      float w=.64*exp2(.4*f);
      pieces[i]=Piece(vec3(0,3.43-f*.955+.125*cos(a+f),0),
        yaw(.52*f+.4+.7*sin(a+f*.42)+pointer.x*.67)*pitch(1.570796),
        vec3(w,w,.082),i==0?gold:i==1?emerald:i==2?pink:blue);
    }
  }
}

float noiseAt(vec2 uv) {return textureLod(grain,uv,0.).x-.5;}
float surface(vec2 uv) {
  return noiseAt(uv*.008)*.039+noiseAt(uv*.021)*.045+noiseAt(uv*.076)*.041+
    noiseAt(uv*.31)*.058+noiseAt(uv*.74)*.067;
}
float concrete(vec2 uv,bool floorPlane) {
  float c=surface(uv);
  vec2 scale=floorPlane?vec2(2.67,3.27):vec2(2.96,1.48);
  vec2 b=uv/scale;
  vec2 gap=(fract(b+.5)-.5)*scale;
  c+=noiseAt((floor(b)+.5)/512.)*(floorPlane?.016:.029);
  c-=.114*line(min(abs(gap.x),abs(gap.y)),.009+px);
  c+=.052*line(min(abs(gap.x-.008),abs(gap.y-.009)),.008+px);
  if(!floorPlane) {
    vec2 h=(fract(b*vec2(4,2))-.5)*.74;
    float d=length(h);
    c-=.34*cover(d-.015,.004);
    c+=.135*line(d-.018,.008)*sign(h.y);
  }
  return c;
}
// The signed distance in a pane's plane controls the antialiased edge,
// the size of the sun's penumbra, and the softer floor reflection.
float shape(vec2 p,vec2 extent) {
  vec2 d=abs(p)-extent;
  return scene==1 ? length(p)-extent.x : max(d.x,d.y);
}
float project(Piece obj,vec3 p,vec3 d,out float t) {
  vec3 q=(p-obj.center)*obj.axes;
  vec3 v=d*obj.axes;
  if(abs(v.z)<.00001) { t=-1.; return 99.; }
  t=-q.z/v.z;
  return shape(q.xy+t*v.xy,obj.halfSize.xy);
}
// Bright high windows, a long overhead opening and the dark reveal of
// the far wall are also visible from inside polished edges.
vec3 studio(vec3 p,vec3 r) {
  vec3 v=vec3(.38,.39,.42)+.24*r.y;
  vec2 high=p.xy+r.xy*((6.-p.z)/max(r.z,.001));
  vec2 sky=p.xz+r.xz*((6.5-p.y)/max(r.y,.001));
  float win=cover(abs(high.x-2.)-3.1,.035)*cover(abs(high.y-4.)-2.6,.035)*step(.0,r.z);
  float roof=cover(abs(sky.x-1.)-2.6,.045)*cover(abs(sky.y+.2)-4.5,.04)*step(.0,r.y);
  float bars=smoothstep(.008,.023,abs(fract(high.x*.64)-.5));
  v+=vec3(2.,2.15,2.4)*win*bars + vec3(2.4,2.4,2.38)*roof;
  v+=vec3(.48)*smoothstep(.26,.65,-r.y);
  return v;
}

vec3 room(vec3 eye, vec3 ray) {
  // Intersection with floor, back wall or the left return.
  float tf=eye.y/max(.0001,-ray.y);
  float tw=(eye.z+3.45)/max(.0001,-ray.z);
  float tl=(eye.x+4.6)/max(.0001,-ray.x);
  float t=min(tf,min(tl,tw));
  vec3 p=eye+ray*t;
  bool ground=t==tf;
  bool side=t==tl;
  vec2 uv=ground?p.xz:(side?p.zy:p.xy);
  uv.x+=.52;
  float material=concrete(uv,ground);
  // Skylight: oblique sun on the concrete. The exterior beam cuts a
  // second, narrow line in the direct light.
  vec2 ceiling=p.xz+sun.xz/sun.y*(6.5-p.y);
  float slot=ceiling.x-.52;
  float u=p.x-.84*p.y-1.47*sin(time+.33)-1.21*pointer.x;
  float light=ground?smoothstep(-.06,.06,slot):smoothstep(-.05,.05,u+1.72);
  if(!ground) {
    light*=.94-.84*cover(abs(u+1.17)-.047,.063)-.86*cover(abs(u-.74)-.06,.062);
    light*=1.-.86*cover(abs(p.y-4.18)-.066,.062);
  }
  if(ground) {
    light*=1.-.69*cover(abs(slot-.36)-.031,.066);
    light*=1.-.84*cover(abs(p.z-4.6-.42*p.x)-.21,.07);
  }
  if(side) light=0.;
  float junction=ground?min(p.z+3.45,p.x+4.6):min(p.y,side?p.z+3.45:p.x+4.6);
  float ao=1.-.19*exp(-junction*4.2)-.22*exp(-junction*65.);
  float ambient=.629+.033*p.y+.025*p.x;
  if(side) ambient-=.162;
  if(ground) ambient=.543-.025*p.z;
  vec3 base=vec3(1.,.983,.96);
  vec3 filterColor=white;
  vec3 bounce=vec3(0.);
  vec3 mirror=white;
  float filtered=0.;
  float contact=0.;
  for(int i=0;i<4;i++) {
    Piece o=pieces[i];
    float q;
    float d=project(o,p,sun,q);
    float pen=.012+.009*max(q,0.);
    float k=cover(d,pen)*smoothstep(-.001,.02,q);
    filterColor*=mix(white,o.tint,k*.93);
    filtered=max(filtered,k);
    // A small band of focused light at the bevel, plus a broad
    // low-frequency approximation of light returned by the room.
    bounce+=.15*o.tint*line(d+.027,pen*2.)*step(0.,q);
    vec3 local=(p-o.center)*o.axes;
    vec3 delta=max(abs(local)-o.halfSize,vec3(0));
    float dist=length(delta);
    bounce+=.28*(o.tint-.36)*exp(-1.23*dist);
    bounce+=.12*(o.tint-.32)*exp(-abs(d)*1.69)*step(0.,q);
    contact+=.19*exp(-3.2*dist);
    if(ground) {
      vec3 r=reflect(ray,vec3(0,1,0));
      float m=project(o,p,r,q);
      float spread=.026+.048*max(q,0.);
      float reflection=cover(m+material*.9,spread)*step(0.,q)*exp(-.235*abs(q));
      mirror*=mix(white,o.tint,reflection*.77);
    }
  }
  float direct=light*(ground?.415:.215);
  vec3 color=base*(ambient+direct)*ao;
  color*=mix(white,filterColor,.79*filtered);
  color=(color+bounce-contact)*mirror;
  color-=.20*line(junction,.014);
  return color*(1.+material);
}

// Front and back faces of a finite, thick slab. Local cylinder
// intersections replace the four edge faces in Orbit.
struct Hit {
  float t;
  float farT;
  vec3 normal;
  float rim;
  float edge;
  float layer;
};
Hit intersect(Piece o, vec3 eye, vec3 ray) {
  vec3 p=(eye-o.center)*o.axes;
  vec3 d=ray*o.axes;
  vec3 h=o.halfSize;
  vec3 a=(-h-p)/d, b=(h-p)/d;
  vec3 lo=min(a,b), hi=max(a,b);
  float t=max(lo.x,lo.y), u=min(hi.x,hi.y);
  if(scene==1) {
    float x=dot(p.xy,d.xy), y=max(.00001,dot(d.xy,d.xy));
    float disc=x*x-y*(dot(p.xy,p.xy)-h.x*h.x);
    if(disc<0.)return Hit(-1.,0.,vec3(0),0.,0.,0.);
    float w=sqrt(disc);
    t=(-x-w)/y; u=(-x+w)/y;
  }
  float t0=max(t,lo.z), t1=min(u,hi.z);
  if(t0>t1||t1<0.)return Hit(-1.,0.,vec3(0),0.,0.,0.);
  vec3 at=p+d*t0;
  bool face=lo.z>=t;
  vec3 n=vec3(0,0,-sign(d.z));
  if(!face) n=scene==1? vec3(normalize(at.xy),0):
    lo.x>lo.y?vec3(-sign(d.x),0,0):vec3(0,-sign(d.y),0);
  float rim=face ? -shape(at.xy,h.xy) : h.z-abs(at.z);
  // Back bevel is visible through the front face.
  vec3 through=refract(d,vec3(0,0,-sign(d.z)),.669);
  vec2 onBack=at.xy+through.xy*(2.*h.z/abs(through.z));
  float back=-shape(onBack,h.xy);
  return Hit(t0,t1,o.axes*n,rim,face?back:-1.,face?1.:(at.z/h.z*.5+.5));
}

vec3 transmit(vec3 color,Piece o,Hit hit,vec3 eye,vec3 ray) {
  vec3 p=eye+hit.t*ray;
  float f=1.-abs(dot(hit.normal,ray));
  float fresnel=.043+.64*pow(max(f,0.),3.8);
  vec3 r=reflect(ray,hit.normal);
  vec3 reflected=studio(p,r);
  vec3 reflection=white;
  for(int j=0;j<4;j++) {
    float q;
    float dist=project(pieces[j],p,r,q);
    float amount=cover(dist,.012)*step(.02,q);
    reflection*=mix(white,pieces[j].tint,amount*.9);
  }
  reflected*=reflection;
  color*=mix(white,reflection,.18+.37*f);
  float edge=hit.edge;
  float rim=hit.rim;
  float depth=min(2.,(hit.farT-hit.t)/o.halfSize.z*.5);
  vec3 tint=o.tint;
  vec3 inside=color*mix(white,tint, .95+.047*min(1.,depth-1.));
  inside+=.127*tint*sat(.15+p.y*.225);
  inside*=1.-.187*sat(depth-1.);
  inside+=reflected*fresnel;
  if(edge<0.) {
    // Reflected dark and specular bands in the polished, cut sides.
    float w=hit.layer;
    bool internal=edge>-.999;
    vec3 side=tint*tint*(.08+.43*sat(p.y*.35+.31*r.x+.32*r.z));
    side+=reflected*(.023+.15*f*f);
    if(internal) {
      float stopDist=abs(edge)/o.halfSize.z;
      side+=tint*tint*(.21+.15*sin(stopDist*5.+p.x+p.z));
      side+=.51*tint*line(stopDist-.09,.06);
      side+=.16*color*tint;
    } else {
      side*=.75+.23*sin(w*6.28+r.y*7.);
      side+=tint*.55*line(w-.91,.085);
      side+=white*.35*line(w-.072,.047);
      side+=.45*tint*line(w-.26,.05);
      side+=.26*color*tint*line(w-.53,.32);
    }
    inside=side;
  }
  inside*=1.-.72*cover(rim-.009,.004);
  inside+=white*(.55*line(rim-.013,.004)+.19*line(edge-.006,.004));
  return inside;
}

void main(){
  vec2 uv=(gl_FragCoord.xy-size*.5)/min(size.x,size.y);
  px=5.8/min(size.x,size.y);
  arrange();
  vec3 target=vec3(0,1.74,0);
  float radius=8.6;
  float theta=.14*pointer.x+.065*sin(time+.4);
  float tilt=.247+.058*pointer.y;
  float zoom=.356;
  if(scene==1){target.y=1.8;tilt=.296+.076*pointer.y;zoom=.364;}
  if(scene==2){target.y=1.83;tilt=.57+.073*pointer.y;zoom=.344;theta+=.24;}
  mat3 camera=yaw(theta)*pitch(-tilt);
  vec3 eye=target+camera[2]*radius;
  vec3 ray=camera*normalize(vec3(uv*zoom*2.,-1));
  // For a flat slab, the exiting ray remains parallel. Accumulate
  // the displacement through the medium before sampling the gallery.
  Hit hits[4];
  vec3 offset=vec3(0.);
  for(int i=0;i<4;i++) {
    Piece o=pieces[i];
    hits[i]=intersect(o,eye,ray);
    if(hits[i].t>0. && hits[i].edge>=0.) {
      vec3 n=hits[i].normal;
      vec3 r=refract(ray,n,.669);
      float path=2.*o.halfSize.z/max(.01,abs(dot(n,r)));
      offset+=path*(r-ray*dot(ray,r));
    }
  }
  vec3 color=room(eye+offset,ray);
  if(scene==0) {
    for(int i=0;i<4;i++) {
      Piece o=pieces[i];
      for(int k=0;k<2;k++){
        vec3 at=o.center+o.axes[0]*((float(k)-.5)*o.halfSize.x*1.55);
        vec2 crossSection=normalize(vec2(ray.z,-ray.x));
        float dx=dot(at.xz-eye.xz,crossSection);
        float dh=eye.y+ray.y*(at.z-eye.z)/ray.z-at.y-o.halfSize.y;
        float cap=cover(abs(dh-.023)-.032,.003);
        float width=.0024+.015*cap;
        float wire=cover(abs(dx)-width,px*.71)*step(-.006,dh);
        color=mix(color,vec3(.17+.71*line(dx+.004,.006)*cap),wire);
      }
    }
  }
  for(int j=0;j<4;j++) {
    int i=scene==1 ? (j==0?2:j==1?3:j==2?0:1) : scene==2? 3-j:j;
    Piece o=pieces[i];
    Hit hit=hits[i];
    if(hit.t>0.)color=transmit(color,o,hit,eye,ray);
  }
  color=clamp((color-.52)*1.045+.52,0.,1.);
  color+=noiseAt(gl_FragCoord.xy/512.)*.031;
  fragColor=vec4(color,1.);
}`;
