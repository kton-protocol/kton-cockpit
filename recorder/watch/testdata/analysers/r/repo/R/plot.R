source("R/helpers.R")
d <- keep(read.csv("data/clean.csv"))
png("out/fig.png"); plot(d$TIME, d$DV, main = cfg$title); dev.off()
