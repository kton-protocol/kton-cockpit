#!/bin/sh
# gen.sh <dir> [seed]: a synthetic population-PK project, the same for the same seed. Small sh and Python
# scripts stand in for R, Python, NONMEM, PsN and Quarto, so it runs anywhere with sh, awk and python3:
#
#   data/raw/pk_v1.csv, pk_v2.csv   delivered data, two revisions (v2 corrects one concentration)
#   R/01_derive.R      raw -> data/derived/pk.csv            (the NONMEM dataset)
#   R/02_qc.R          derived -> figures/qc/qc.csv
#   R/03_eda.R         derived -> figures/eda/summary.csv    (R stand-in)
#   py/eda_extra.py    derived -> figures/eda/extra.csv      (Python, read by the language hook, L2)
#   models/run1-3, run10, run11 (covariate), run20 (IIV)     `; based_on:` lines as a modeller writes them
#   R/04_vpc.R         run20 -> figures/vpc/vpc.csv          (PsN vpc stand-in)
#   R/05_compare.R     every .ext -> tables/compare.csv
#   report/report.qmd  compare + vpc -> report/report.html   (quarto stand-in, bin/quarto)
#   bin/static_tool    a static binary the shim cannot see (L4: declared by hand); only if gcc -static works
#
# The fake nmfe75 is deterministic: the objective value is a function of the model and the data bytes.
set -eu
D=${1:?usage: gen.sh <dir> [seed]}
SEED=${2:-1}
mkdir -p "$D"/data/raw "$D"/R "$D"/py "$D"/models "$D"/report "$D"/bin
cd "$D"

# Delivered data: 6 subjects x 5 times, concentrations from the seed.
awk -v s="$SEED" 'BEGIN{srand(s); print "ID,TIME,DV,WT"
  for(i=1;i<=6;i++){wt=50+int(rand()*40); for(t=0;t<=4;t++){dv=(t==0)?0:sprintf("%.2f",(10+rand()*5)*exp(-0.3*t)*t); print i","t","dv","wt}}}' > data/raw/pk_v1.csv
awk -F, 'NR==8{$3=$3+1; OFS=","} {print}' OFS=, data/raw/pk_v1.csv > data/raw/pk_v2.csv
cp data/raw/pk_v1.csv data/raw/pk.csv # the revision in use; P3 copies v2 over it

cat > R/01_derive.R <<'SH'
mkdir -p data/derived
awk -F, 'NR==1{print "ID,TIME,DV,WT,MDV"; next} {print $1","$2","$3","$4","($2==0)}' data/raw/pk.csv > data/derived/pk.csv
SH
cat > R/02_qc.R <<'SH'
mkdir -p figures/qc
awk -F, 'NR>1{n++; if($3<0)neg++} END{print "check,value"; print "rows," n; print "negative," neg+0}' data/derived/pk.csv > figures/qc/qc.csv
SH
cat > R/03_eda.R <<'SH'
mkdir -p figures/eda
awk -F, 'NR>1 && $5==0{s[$2]+=$3; n[$2]++} END{print "time,mean"; for(t in s) print t "," s[t]/n[t]}' data/derived/pk.csv | sort > figures/eda/summary.csv
SH
cat > py/eda_extra.py <<'PY'
import csv, os
os.makedirs("figures/eda", exist_ok=True)
rows = list(csv.DictReader(open("data/derived/pk.csv")))
cmax = {}
for r in rows:
    cmax[r["ID"]] = max(cmax.get(r["ID"], 0.0), float(r["DV"]))
with open("figures/eda/extra.csv", "w") as f:
    f.write("id,cmax\n")
    for k in sorted(cmax, key=int):
        f.write("%s,%.2f\n" % (k, cmax[k]))
PY

model() { # model <name> <based_on or -> <theta line>
  {
    [ "$2" = - ] || echo "; based_on: $2"
    echo "\$PROBLEM $1"
    echo "\$DATA ../data/derived/pk.csv"
    echo "$3"
  } > "models/$1.mod"
}
model run1  -     '$THETA 1 ; CL'
model run2  run1  '$THETA 1 ; CL
$OMEGA 0.1 ; IIV CL'
model run3  run2  '$THETA 1 0.5 ; CL KA'
model run10 run2  '$THETA 1 0.75 ; CL WT-on-CL'
model run11 run10 '$THETA 1 0.75 1 ; CL WT-on-CL WT-on-V'
model run20 run2  '$THETA 1
$OMEGA 0.1 0.1 ; IIV CL V'

cat > R/04_vpc.R <<'SH'
mkdir -p figures/vpc
awk 'NR>1{print}' models/run20.ext > /dev/null
awk -F, 'NR>1{n[$2]++} END{print "time,n"; for(t in n) print t "," n[t]}' data/derived/pk.csv | sort > figures/vpc/vpc.csv
cat models/run20.ext >> figures/vpc/vpc.csv
SH
cat > R/05_compare.R <<'SH'
mkdir -p tables
{ echo "model,ofv"; for m in run1 run2 run3 run10 run11 run20; do echo "$m,$(awk 'NR==2{print $2}' models/$m.ext)"; done; } > tables/compare.csv
SH
cat > report/report.qmd <<'QMD'
# Report
Compare: tables/compare.csv
VPC: figures/vpc/vpc.csv
QMD
cat > bin/quarto <<'SH'
#!/bin/sh
# quarto render report/report.qmd: the report from the tables it names
q=$2; out=$(dirname "$q")/$(basename "$q" .qmd).html
{ echo "<html><body>"; cat "$q"; cat tables/compare.csv figures/vpc/vpc.csv; echo "</body></html>"; } > "$out"
SH
chmod +x bin/quarto

# A static binary the shim cannot see: it reads data/derived/pk.csv and writes tables/static.txt.
if command -v gcc >/dev/null 2>&1; then
  cat > bin/static_tool.c <<'C'
#include <stdio.h>
int main(void){FILE*i=fopen("data/derived/pk.csv","r"),*o=fopen("tables/static.txt","w");int c,n=0;
if(!i||!o)return 1;while((c=fgetc(i))!=EOF)if(c=='\n')n++;fprintf(o,"lines %d\n",n);return 0;}
C
  gcc -static -O2 -o bin/static_tool bin/static_tool.c 2>/dev/null || rm -f bin/static_tool
  rm -f bin/static_tool.c
fi
