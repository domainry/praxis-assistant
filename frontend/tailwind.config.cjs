const shadcn = require("./shadcn-tailwind-preset.cjs")

module.exports = {
  presets: [shadcn],
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
}
