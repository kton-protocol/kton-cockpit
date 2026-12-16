# exploration, sourced from the R console: mean concentration per time
d <- read.csv("nm_data.csv")
m <- aggregate(DV ~ TIME, data = d, FUN = mean)
write.csv(m, "eda.csv", row.names = FALSE, quote = FALSE)
