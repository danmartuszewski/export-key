# Changelog

## [1.2.1](https://github.com/danmartuszewski/export-key/compare/v1.2.0...v1.2.1) (2026-12-29)


### Performance Improvements

* sped up key listing, selection and export ([c1ea702](https://github.com/danmartuszewski/export-key/commit/c1ea702d8adaa30956cec7451910b49b078e843d))

## [1.2.0](https://github.com/danmartuszewski/export-key/compare/v1.1.0...v1.2.0) (2026-12-22)


### Features

* speed up exports from 1Password ([d621696](https://github.com/danmartuszewski/export-key/commit/d621696c6a719662f08276ed9d935a765e0efc64))


### Bug Fixes

* detect terminal colors once in list ([28bc8d1](https://github.com/danmartuszewski/export-key/commit/28bc8d1c3ecf8e69ac911eb3b9fbdf4b9813b25e))
* don't export a project variant instead of a new plain key ([965772b](https://github.com/danmartuszewski/export-key/commit/965772b7ed99986229aa25fd00238828d92edad7))
* never export an outdated key from a cached listing ([c384a06](https://github.com/danmartuszewski/export-key/commit/c384a06e89c3b5a8392c436736b04a6242b755ae))
* print completion candidates to stdout ([fdc0cc3](https://github.com/danmartuszewski/export-key/commit/fdc0cc3f86578701faf9cb003f77e799ae48e05c))
* quote exported values literally ([78968cb](https://github.com/danmartuszewski/export-key/commit/78968cb8daab7ac53056422b870d4694332ff97f))
* reject unsupported shells in completion ([834cde9](https://github.com/danmartuszewski/export-key/commit/834cde9a4903c5ee6627037cfceb5b2931bbce59))
* report the version when installed with go install ([3e608c8](https://github.com/danmartuszewski/export-key/commit/3e608c8f3a82811a2ce517463f3df44621c967bd))

## [1.1.0](https://github.com/danmartuszewski/export-key/compare/v1.0.0...v1.1.0) (2026-02-19)


### Features

* add ctrl+a to export all visible keys at once ([699e699](https://github.com/danmartuszewski/export-key/commit/699e699740fbbe7ccee36462b49034b7d2aff243))
* bottom-align TUI picker in tall terminals ([b4ad73f](https://github.com/danmartuszewski/export-key/commit/b4ad73f3ba20ab2155a355d144dcbcb47c1cca6f))
* cache 1Password item list for 30s ([c6eb5a5](https://github.com/danmartuszewski/export-key/commit/c6eb5a5f1d80c26484d9794faab7daef7e47c05c))
* support comma-separated multi-project key assignment ([6a2a8c8](https://github.com/danmartuszewski/export-key/commit/6a2a8c8db34a840112b5a9c5edd7f9fb7b7efd8c))


### Bug Fixes

* number input UX, color support in Warp, and macOS install ([725dbc2](https://github.com/danmartuszewski/export-key/commit/725dbc2fa379ef5d877e8c26a5db41aee82994a5))

## 1.0.0 (2026-02-16)


### Features

* initial implementation of export-key CLI ([9814e9d](https://github.com/danmartuszewski/export-key/commit/9814e9d4a7e8886537a81183d97c95ae9d761a90))


### Bug Fixes

* add missing cmd/ directory and fix lint CI ([12846e6](https://github.com/danmartuszewski/export-key/commit/12846e6d6d713f249a28e623d205570a2e297346))
* check error returns in config tests ([89d1039](https://github.com/danmartuszewski/export-key/commit/89d1039e5fa658f23a8c04e6a4445012e2852660))
* check error returns in dotenv tests ([fa22a42](https://github.com/danmartuszewski/export-key/commit/fa22a42c083ce7b769b26c208d2e6afdf79a917b))
