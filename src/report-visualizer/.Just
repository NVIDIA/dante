# Init report visualizer
[group("report-visualizer")]
[working-directory: "./src/report-visualizer"]
rv-init:
    npm i

[group("report-visualizer")]
[working-directory: "./src/report-visualizer"]
rv-build: rv-init
    npm run build

[group("report-visualizer")]
[working-directory: "./src/report-visualizer"]
rv-run:
    npm run dev

[group("report-visualizer")]
[working-directory: "./src/report-visualizer"]
rv-vet: rv-init
    npm run lint
