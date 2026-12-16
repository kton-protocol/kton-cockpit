; based_on: run1
$PROBLEM run1 with a lag time
$INPUT ID TIME DV
$DATA "../data/pk.csv" IGNORE=@
$INCLUDE common.inc
$ESTIMATION METHOD=1 INTER
