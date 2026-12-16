source("R/helpers.R")
raw <- read.csv("data/raw.csv")
write.csv(keep(raw), "data/clean.csv", row.names = FALSE)
