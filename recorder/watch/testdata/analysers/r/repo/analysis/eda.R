d <- read.csv("../data/clean.csv")
write.csv(summary(d), "../out/eda.csv")
