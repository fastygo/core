#!/usr/bin/env python3
"""Verify WCAG AA contrast of Adminity skin CSS files. No dependencies."""
import math, os, re, sys

BASE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
REQUIRED = [
 ("foreground","background"),
 ("primary-foreground","primary"),
 ("muted-foreground","background"),
]
EXTRA = [
 ("card-foreground","card"),
 ("popover-foreground","popover"),
 ("secondary-foreground","secondary"),
 ("muted-foreground","muted"),
 ("muted-foreground","card"),
 ("muted-foreground","sidebar"),
 ("accent-foreground","accent"),
 ("destructive-foreground","destructive"),
 ("destructive","background"),
 ("primary","background"),
 ("sidebar-foreground","sidebar"),
 ("sidebar-primary-foreground","sidebar-primary"),
 ("sidebar-accent-foreground","sidebar-accent"),
 ("success","success-soft"),
 ("warning","warning-soft"),
 ("danger","danger-soft"),
]
NONTEXT = [
 ("ring","background"),("input","background"),("sidebar-ring","sidebar"),
 *[(f"chart-{i}","card") for i in range(1,6)],
]

def rgb(value):
 m=re.fullmatch(r"oklch\(\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)\s*\)",value.strip())
 if not m: raise ValueError(f"Unsupported color: {value}")
 l,c,h=map(float,m.groups())
 a=c*math.cos(math.radians(h)); b=c*math.sin(math.radians(h))
 L=(l+.3963377774*a+.2158037573*b)**3
 M=(l-.1055613458*a-.0638541728*b)**3
 S=(l-.0894841775*a-1.291485548*b)**3
 lin=[
  4.0767416621*L-3.3077115913*M+.2309699292*S,
 -1.2684380046*L+2.6097574011*M-.3413193965*S,
 -0.0041960863*L-.7034186147*M+1.707614701*S]
 if any(v<-.0001 or v>1.0001 for v in lin):
  raise ValueError(f"Color outside sRGB gamut: {value}")
 # Quantize to 8-bit sRGB, as rendered by a typical display.
 out=[]
 for v in lin:
  v=min(1,max(0,v))
  enc=12.92*v if v<=.0031308 else 1.055*v**(1/2.4)-.055
  enc=round(enc*255)/255
  out.append(enc/12.92 if enc<=.04045 else ((enc+.055)/1.055)**2.4)
 return out

def contrast(a,b):
 def lum(x): return .2126*x[0]+.7152*x[1]+.0722*x[2]
 x,y=lum(rgb(a)),lum(rgb(b))
 return (max(x,y)+.05)/(min(x,y)+.05)

def parse(skin):
 path=os.path.join(BASE,"skins",skin+".css")
 text=re.sub(r"/\*.*?\*/","",open(path).read(),flags=re.S)
 light=dark=None
 for m in re.finditer(r"([^{}]+)\{([^{}]*)\}",text):
  selector=m.group(1)
  if f'[data-skin="{skin}"]' not in selector or "--background:" not in m.group(2):continue
  values=dict(re.findall(r"--([\w-]+)\s*:\s*([^;]+);",m.group(2)))
  if re.search(r"color-scheme:\s*dark",m.group(2)):dark=values
  else:light=values
 if light is None or dark is None:raise ValueError(f"{path}: missing light or dark tokens")
 return light,{**light,**dark}

def main():
 failed=0;total=0
 print("| Skin | Mode | Foreground / background | Primary foreground / primary | Muted foreground / background |")
 print("| --- | --- | ---: | ---: | ---: |")
 for skin in ["sky","minimal","grafite"]:
  for mode,v in zip(["light","dark"],parse(skin)):
   required=[]
   for pairs,minimum in [(REQUIRED,4.5),(EXTRA,4.5),(NONTEXT,3)]:
    for fg,bg in pairs:
     ratio=contrast(v[fg],v[bg]);total+=1
     if pairs is REQUIRED:required.append(f"{ratio:.2f}:1")
     if ratio<minimum:
      failed+=1
      print(f"FAIL {skin} {mode}: {fg} / {bg} = {ratio:.2f}:1 (minimum {minimum}:1)",file=sys.stderr)
   print("| "+" | ".join([skin,mode,*required])+" |")
 print(f"\n{total} checks, {failed} failures.")
 return 1 if failed else 0

if __name__=="__main__":
 sys.exit(main())
