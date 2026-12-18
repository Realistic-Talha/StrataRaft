"""Build the paper's figures (run from the project root).

1. Draw the charts in paper mode (narrow, large text):
     $env:CDRAFT_PAPER=1; ./bin/cdraft.exe report -dir results; ./bin/cdraft.exe report -dir results_mem
2. python paper/make_figs.py   (needs Google Chrome; converts SVG to vector PDF, drops in-chart titles)
3. cd paper; pdflatex main.tex; pdflatex main.tex
"""
import re,subprocess,sys,os
CH=r"C:/Program Files/Google/Chrome/Application/chrome.exe"
import tempfile
S=tempfile.mkdtemp()
os.makedirs(S,exist_ok=True)
jobs=[(f"results/charts_paper/{n}.svg",n) for n in "adaptive dist_all domains_all fault_domain fault_gl fault_gl-domain fault_gl-follower overall_all overall_write overall_read readratio_avg readratio_p99 topo_all".split()]
jobs.append(("results_mem/charts_paper/overall_all.svg","mem_overall_all"))
for src,out in jobs:
    s=open(src,encoding='utf-8').read()
    W,H=map(float,re.search(r'viewBox="0 0 (\S+) (\S+)"',s).groups())
    s=re.sub(r'<text[^>]*font-weight="600"[^>]*>.*?</text>','',s,count=1)  # drop in-chart title
    off=28 if 'polyline' not in s else 24
    s=re.sub(r'viewBox="[^"]*" width="[^"]*" height="[^"]*"',f'viewBox="0 {off} {W:.0f} {H-off:.0f}" width="{W:.0f}" height="{H-off:.0f}"',s,count=1)
    s=s.replace('<rect width="100%" height="100%" fill="#ffffff"/>','')
    html=f'<!DOCTYPE html><html><head><style>@page{{size:{W:.0f}px {H-off:.0f}px;margin:0}}html,body{{margin:0;padding:0}}svg{{display:block}}</style></head><body>{s}</body></html>'
    p=f"{S}/{out}.html"; open(p,'w',encoding='utf-8').write(html)
    subprocess.run([CH,"--headless=new","--disable-gpu","--no-pdf-header-footer","--print-to-pdf="+os.path.abspath(f"paper/figs/{out}.pdf"),"file:///"+p.replace(os.sep,"/")],capture_output=True)
    print(out)
