$PROBLEM base model
; a comment that says $DATA nothere.csv
$INPUT ID TIME DV
$DATA ../data/pk.csv IGNORE=@
$SUBROUTINE ADVAN2 TRANS2
$INCLUDE common.inc
$ESTIMATION METHOD=1 INTER MAXEVAL=9999 MSFO=run1.msf
$COVARIANCE
$TABLE ID TIME DV NOPRINT ONEHEADER FILE=sdtab1
$TABLE ID CL V
  NOPRINT FILE=patab1   ; on the record's second line
