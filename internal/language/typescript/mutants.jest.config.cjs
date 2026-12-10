// mutants writes the folder of the project, the paths of the run, its overlay and its coverage above this text.
const { realpathSync, writeFileSync } = require('node:fs')
const { createRequire } = require('node:module')
const path = require('node:path')

// jestConfigPackage gives the jest-config of the jest that the project installed, through jest and jest-cli, because a
// project that links only jest, as pnpm does, cannot require jest-config.
function jestConfigPackage() {
  const fromProject = createRequire(path.join(projectFolder, 'package.json'))
  const fromJest = createRequire(fromProject.resolve('jest'))
  return createRequire(fromJest.resolve('jest-cli'))('jest-config')
}

function globOf(root, realFile) {
  return path
    .relative(realpathSync(root), realFile)
    .split(path.sep)
    .join('/')
    .replace(/[\[\]{}()*?!+@]/g, '\\$&')
}

// overlayTransform gives a transform for the original file of the overlay alone, which jest takes before each transform
// of the project, also for a file that no transform of the project matches.
function overlayTransform(projectTransforms) {
  const original = realpathSync(overlay.originalPath)
  const [, projectTransformerPath, projectOptions] =
    projectTransforms.find(([pattern]) => new RegExp(pattern).test(original)) ?? []
  const pattern = `^${original.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`
  return { [pattern]: [paths.transformer, { projectTransformerPath, projectOptions, mutatedPath: overlay.mutatedPath }] }
}

module.exports = async () => {
  const { readInitialOptions, normalize } = jestConfigPackage()
  const { config, configPath } = await readInitialOptions(projectFolder, { skipMultipleConfigError: true })
  if (config.projects !== undefined) {
    throw new Error('MUTANTS_WORKSPACE: mutants does not run a jest config with more than one project')
  }
  const { options } = await normalize({ ...config, rootDir: config.rootDir ?? projectFolder }, {}, configPath)
  if (coverage) {
    // babel-plugin-istanbul instruments no file outside rootDir, so the coverage cannot show that no test runs such a
    // file.
    const root = realpathSync(options.rootDir)
    const unmeasured = coverage.changed.filter((file) => path.relative(root, file).startsWith('..'))
    writeFileSync(paths.unmeasuredFile, JSON.stringify(unmeasured))
  }
  const transform = Object.fromEntries(
    options.transform.map(([pattern, transformerPath, transformerOptions]) => [pattern, [transformerPath, transformerOptions]]),
  )
  return {
    ...config,
    rootDir: options.rootDir,
    transform: overlay ? { ...overlayTransform(options.transform), ...transform } : transform,
    cache: false,
    cacheDirectory: paths.cacheFolder,
    watchman: false,
    ci: true,
    bail: overlay ? 1 : 0,
    collectCoverage: coverage !== null,
    coverageProvider: 'babel',
    coverageReporters: ['json'],
    coverageDirectory: paths.coverageFolder,
    collectCoverageFrom: coverage ? coverage.changed.map((file) => globOf(options.rootDir, file)) : undefined,
    coveragePathIgnorePatterns: [],
    coverageThreshold: undefined,
  }
}
