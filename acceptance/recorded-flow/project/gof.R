# goodness of fit of a run: Rscript gof.R run1 -> gof.png
run <- commandArgs(trailingOnly = TRUE)[1]
lst <- readLines(paste0(run, ".lst"))
d <- read.csv("nm_data.csv")
png("gof.png", width = 480, height = 360, type = "cairo")
plot(d$TIME, d$DV, xlab = "time", ylab = "concentration", main = paste(run, "-", length(lst), "lines of listing"))
invisible(dev.off())
