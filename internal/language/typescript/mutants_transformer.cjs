// The jest wrapper config gives this transformer only the original file of a mutant run.
const { readFileSync } = require('node:fs')
const { pathToFileURL } = require('node:url')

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
  async createTransformer({ projectTransformerPath, projectOptions, mutatedPath }) {
    const mutatedSource = readFileSync(mutatedPath, 'utf8')
    if (!projectTransformerPath) {
      return { process: () => ({ code: mutatedSource }) }
    }
    const loaded = await load(projectTransformerPath)
    const exported = loaded.default ?? loaded
    const projectTransformer =
      typeof exported.createTransformer === 'function' ? await exported.createTransformer(projectOptions) : exported
    // jest gives each transformer the options of its transform as transformerConfig, and here those are the options of
    // this transformer.
    const projectTransformOptions = (transformOptions) => ({ ...transformOptions, transformerConfig: projectOptions })
    const transformer = { canInstrument: projectTransformer.canInstrument }
    if (projectTransformer.process) {
      transformer.process = (_text, file, transformOptions) =>
        projectTransformer.process(mutatedSource, file, projectTransformOptions(transformOptions))
    }
    if (projectTransformer.processAsync) {
      transformer.processAsync = (_text, file, transformOptions) =>
        projectTransformer.processAsync(mutatedSource, file, projectTransformOptions(transformOptions))
    }
    if (projectTransformer.getCacheKey) {
      transformer.getCacheKey = (_text, file, transformOptions) =>
        projectTransformer.getCacheKey(mutatedSource, file, projectTransformOptions(transformOptions))
    }
    if (projectTransformer.getCacheKeyAsync) {
      transformer.getCacheKeyAsync = (_text, file, transformOptions) =>
        projectTransformer.getCacheKeyAsync(mutatedSource, file, projectTransformOptions(transformOptions))
    }
    return transformer
  },
}
