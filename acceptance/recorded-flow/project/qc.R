# QC of the delivered data: rows without a concentration go, the rest is NONMEM's dataset
d <- read.csv("data/raw.csv")
d <- d[!is.na(d$DV), c("ID", "TIME", "DV")]
write.csv(d, "nm_data.csv", row.names = FALSE, quote = FALSE)
