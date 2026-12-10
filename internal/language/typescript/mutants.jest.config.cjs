// mutants writes the folder of the project, the paths of the run, its overlay and its coverage above this text.
const { createRequire } = require('node:module')
const path = require('node:path')

// jestConfigPackage gives the jest-config of the jest that the project installed, through jest and jest-cli, because a
// project that links only jest, as pnpm does, cannot require jest-config.
function jestConfigPackage() {
  const fromProject = createRequire(path.join(projectFolder, 'package.json'))
  const fromJest = createRequire(fromProject.resolve('jest'))
  return createRequire(fromJest.resolve('jest-cli'))('jest-config')
}

module.exports = async () => {
  const { readInitialOptions, normalize } = jestConfigPackage()
  const { config, configPath } = await readInitialOptions(projectFolder, { skipMultipleConfigError: true })
  if (config.projects !== undefined) {
    throw new Error('MUTANTS_WORKSPACE: mutants does not run a jest config with more than one project')
  }
  const { options } = await normalize({ ...config, rootDir: config.rootDir ?? projectFolder }, {}, configPath)
  const transform = {}
  for (const [pattern, projectTransformerPath, projectOptions] of options.transform) {
    transform[pattern] = overlay
      ? [paths.transformer, { projectTransformerPath, projectOptions, ...overlay }]
      : [projectTransformerPath, projectOptions]
  }
  return {
    ...config,
    rootDir: options.rootDir,
    transform,
    cache: false,
    cacheDirectory: paths.cacheFolder,
    watchman: false,
    ci: true,
    bail: overlay ? 1 : 0,
    collectCoverage: coverage !== null,
    coverageReporters: ['json'],
    coverageDirectory: paths.coverageFolder,
    collectCoverageFrom: coverage ? coverage.include : undefined,
    coveragePathIgnorePatterns: [],
    coverageThreshold: undefined,
  }
}
