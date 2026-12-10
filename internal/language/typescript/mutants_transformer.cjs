// mutants wraps each transformer of a jest project in this one, which gives the mutated source for the original file
// and then calls the transformer of the project.
const { readFileSync, realpathSync } = require('node:fs')
const { pathToFileURL } = require('node:url')

function real(file) {
  try {
    return realpathSync(file)
  } catch {
    return file
  }
}

async function load(path) {
  try {
    return require(path)
  } catch (error) {
    if (error.code !== 'ERR_REQUIRE_ESM') {
      throw error
    }
    return import(pathToFileURL(path).href)
  }
}

module.exports = {
  async createTransformer({ projectTransformerPath, projectOptions, originalPath, mutatedPath }) {
    const loaded = await load(projectTransformerPath)
    const exported = loaded.default ?? loaded
    const projectTransformer =
      typeof exported.createTransformer === 'function' ? await exported.createTransformer(projectOptions) : exported
    const original = real(originalPath)
    const mutatedSource = readFileSync(mutatedPath, 'utf8')
    const sourceOf = (text, file) => (real(file) === original ? mutatedSource : text)
    const transformer = { canInstrument: projectTransformer.canInstrument }
    if (projectTransformer.process) {
      transformer.process = (text, file, transformOptions) =>
        projectTransformer.process(sourceOf(text, file), file, transformOptions)
    }
    if (projectTransformer.processAsync) {
      transformer.processAsync = (text, file, transformOptions) =>
        projectTransformer.processAsync(sourceOf(text, file), file, transformOptions)
    }
    if (projectTransformer.getCacheKey) {
      transformer.getCacheKey = (text, file, transformOptions) =>
        projectTransformer.getCacheKey(sourceOf(text, file), file, transformOptions)
    }
    if (projectTransformer.getCacheKeyAsync) {
      transformer.getCacheKeyAsync = (text, file, transformOptions) =>
        projectTransformer.getCacheKeyAsync(sourceOf(text, file), file, transformOptions)
    }
    return transformer
  },
}
