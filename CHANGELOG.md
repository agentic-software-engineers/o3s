# Changelog

## [0.9.0-rc.1](https://github.com/agentic-software-engineers/o3s/compare/v0.8.2...v0.9.0-rc.1) (2026-12-12)


### ⚠ BREAKING CHANGES

* **proxy:** name the CA's files for o3s alone ([#459](https://github.com/agentic-software-engineers/o3s/issues/459))
* **cli:** name homes and reach them from any folder ([#418](https://github.com/agentic-software-engineers/o3s/issues/418))

### Features

* **cage:** base the cage image on Ubuntu 26.04 ([#428](https://github.com/agentic-software-engineers/o3s/issues/428)) ([eaa6cd4](https://github.com/agentic-software-engineers/o3s/commit/eaa6cd46d8e4920dee3ee07f481cfbcc5de4f806))
* **cage:** bridge the cage's loopback to the host's sockets ([#353](https://github.com/agentic-software-engineers/o3s/issues/353)) ([12030cd](https://github.com/agentic-software-engineers/o3s/commit/12030cdde8d496e42a84b0760346abdaa11a0b91))
* **cage:** carry the way out to the containers the cage's Docker runs ([#411](https://github.com/agentic-software-engineers/o3s/issues/411)) ([524be1e](https://github.com/agentic-software-engineers/o3s/commit/524be1e7c93721a96f8351d9361ecb5c0de7e5c9))
* **cage:** feed the relay's services from the home's files ([#349](https://github.com/agentic-software-engineers/o3s/issues/349)) ([ca9395c](https://github.com/agentic-software-engineers/o3s/commit/ca9395c1fde31ca9ab6311ec918ba8644de77615))
* **cage:** hand the proxy's CA to the containers inside the cage ([#426](https://github.com/agentic-software-engineers/o3s/issues/426)) ([45ae2ea](https://github.com/agentic-software-engineers/o3s/commit/45ae2eac77a0d75f38c693fc9ff5143f86e23a7c))
* **cage:** keep one host process per home running ([#351](https://github.com/agentic-software-engineers/o3s/issues/351)) ([c0337ba](https://github.com/agentic-software-engineers/o3s/commit/c0337ba51ffe94ed8c99351755898ed716c4637c))
* **cage:** mount o3s's cage binaries from images ([#493](https://github.com/agentic-software-engineers/o3s/issues/493)) ([037a3b7](https://github.com/agentic-software-engineers/o3s/commit/037a3b77d665f17ed4015ce1ca26ce3b2aab9373))
* **cage:** name a home's stack with o3s init --name ([#413](https://github.com/agentic-software-engineers/o3s/issues/413)) ([7eb15bf](https://github.com/agentic-software-engineers/o3s/commit/7eb15bf7aa47fd65cde6ba2751577bc770a846b1))
* **cage:** reach the proxy as proxy.o3s.internal from inside the cage ([#421](https://github.com/agentic-software-engineers/o3s/issues/421)) ([02bc9b8](https://github.com/agentic-software-engineers/o3s/commit/02bc9b8b95c87ff5a2284d70dcb5368cc8aff028))
* **cage:** run the cage under Sysbox where the engine offers it ([#407](https://github.com/agentic-software-engineers/o3s/issues/407)) ([23dd6e5](https://github.com/agentic-software-engineers/o3s/commit/23dd6e560a4f38ed757592b3a5620b29dd3ff8f2))
* **cage:** run the cage without a network on the host engine ([#366](https://github.com/agentic-software-engineers/o3s/issues/366)) ([651662c](https://github.com/agentic-software-engineers/o3s/commit/651662c11fce983fe23025934ee030f47b013a0a))
* **cage:** size the cage and its VM from the machine, settable per home ([#500](https://github.com/agentic-software-engineers/o3s/issues/500)) ([bc050a9](https://github.com/agentic-software-engineers/o3s/commit/bc050a98af83e8c3f20d63b57065960fe9c5332f))
* **cage:** version the cage image on its own ([#494](https://github.com/agentic-software-engineers/o3s/issues/494)) ([34b3ff0](https://github.com/agentic-software-engineers/o3s/commit/34b3ff041e4add73882c46fc97107b4acd4cab7c))
* **cli:** check that the host runs a VM inside the home's VM ([#325](https://github.com/agentic-software-engineers/o3s/issues/325)) ([cebd078](https://github.com/agentic-software-engineers/o3s/commit/cebd0788112ef9c75a2e7e473c41bcd1828333a3))
* **cli:** collect the cage's logs with o3s cage logs ([#511](https://github.com/agentic-software-engineers/o3s/issues/511)) ([7c8c5da](https://github.com/agentic-software-engineers/o3s/commit/7c8c5da92972a4f207039370536fa6875091d845))
* **cli:** describe a feature's o3s metadata as a schema ([#520](https://github.com/agentic-software-engineers/o3s/issues/520)) ([fed3c82](https://github.com/agentic-software-engineers/o3s/commit/fed3c82a57ddc7989948d8c5c437e7e212ba4bc9))
* **cli:** keep a VM home's files on the host ([#544](https://github.com/agentic-software-engineers/o3s/issues/544)) ([7cd6a2b](https://github.com/agentic-software-engineers/o3s/commit/7cd6a2b3b82c44220070dd18549e6516084c7200))
* **cli:** make init ask nothing but its confirmation ([#438](https://github.com/agentic-software-engineers/o3s/issues/438)) ([95c633e](https://github.com/agentic-software-engineers/o3s/commit/95c633efa73c5d939ee080d2762b433ed1f13ac5))
* **cli:** name homes and reach them from any folder ([#418](https://github.com/agentic-software-engineers/o3s/issues/418)) ([6975a35](https://github.com/agentic-software-engineers/o3s/commit/6975a35e473e54aca4ba3ac93f90a0b3c1ecbd5f))
* **cli:** open a VM home's cage in VS Code ([#440](https://github.com/agentic-software-engineers/o3s/issues/440)) ([c7ddcfb](https://github.com/agentic-software-engineers/o3s/commit/c7ddcfb169c3bcab28b98efc2c3807909b50a0d4))
* **cli:** reach a home's VM over SSH through o3s on every system ([#453](https://github.com/agentic-software-engineers/o3s/issues/453)) ([f149149](https://github.com/agentic-software-engineers/o3s/commit/f149149feb43ed37bf9d8405905f5ecdd2368477))
* **cli:** reach a VM home's cage and files from the host ([#423](https://github.com/agentic-software-engineers/o3s/issues/423)) ([e816749](https://github.com/agentic-software-engineers/o3s/commit/e816749dc623268d4dda1634a32088fb89d294db))
* **cli:** read a feature's run hosts from its run list ([#513](https://github.com/agentic-software-engineers/o3s/issues/513)) ([32e1e29](https://github.com/agentic-software-engineers/o3s/commit/32e1e291b6db93f4afbf74cce54dbfce0347b411))
* **cli:** recreate the cage when its stack changed ([#535](https://github.com/agentic-software-engineers/o3s/issues/535)) ([7333576](https://github.com/agentic-software-engineers/o3s/commit/733357638f143eacf0446987a4275f71dfed83a5))
* **cli:** run o3s as a supervised service ([#539](https://github.com/agentic-software-engineers/o3s/issues/539)) ([f8898b5](https://github.com/agentic-software-engineers/o3s/commit/f8898b523a67dd74bb22c19d31db8e8f03ac963b))
* **dns:** answer names with addresses from a fake-IP store ([#542](https://github.com/agentic-software-engineers/o3s/issues/542)) ([58600b9](https://github.com/agentic-software-engineers/o3s/commit/58600b99ec5037206a28de12e5bd4b2146fae746))
* **dns:** answer the cage's names through the allowlist ([#346](https://github.com/agentic-software-engineers/o3s/issues/346)) ([d3aecde](https://github.com/agentic-software-engineers/o3s/commit/d3aecdedeb9a01bea4696bef3e974f359089c7a0))
* **docs:** add the overview page for the central docs ([#369](https://github.com/agentic-software-engineers/o3s/issues/369)) ([77f5dd2](https://github.com/agentic-software-engineers/o3s/commit/77f5dd2575ed9b554dc7d49e4de4c644beab4547))
* **docs:** name o3s in full in the product switcher ([#370](https://github.com/agentic-software-engineers/o3s/issues/370)) ([eab3d7a](https://github.com/agentic-software-engineers/o3s/commit/eab3d7aa7e850f361de04732d11883d1a8aca7be))
* **proxy:** allow addresses and ranges as rules ([#545](https://github.com/agentic-software-engineers/o3s/issues/545)) ([a6930b6](https://github.com/agentic-software-engineers/o3s/commit/a6930b6b2bce5db192edb0aeee3cfe59e5fe5f0a))
* **proxy:** give rules a phase and serve the build phase ([#495](https://github.com/agentic-software-engineers/o3s/issues/495)) ([608abfd](https://github.com/agentic-software-engineers/o3s/commit/608abfd8b88bd2a634398126b9c448df74a975b6))
* **proxy:** open o3s's own build hosts in a new home ([#540](https://github.com/agentic-software-engineers/o3s/issues/540)) ([cb19786](https://github.com/agentic-software-engineers/o3s/commit/cb19786d9154f37594911d7a5d08e4d657121c9c))
* **proxy:** record every allow decision as an OCSF event ([#516](https://github.com/agentic-software-engineers/o3s/issues/516)) ([23e7d35](https://github.com/agentic-software-engineers/o3s/commit/23e7d350f5761032ebec22fd1ceef14c130c1eb5))
* **proxy:** refuse private and metadata addresses from the first packet ([#338](https://github.com/agentic-software-engineers/o3s/issues/338)) ([ce2627b](https://github.com/agentic-software-engineers/o3s/commit/ce2627b25cef2d0e13aa8794d6593bcb98884817))
* **proxy:** serve the allow-list proxy over the relay ([#334](https://github.com/agentic-software-engineers/o3s/issues/334)) ([2f2fc48](https://github.com/agentic-software-engineers/o3s/commit/2f2fc4827173390b5aa9837d987f84333d5cba9c))
* **proxy:** swap placeholder secrets for their bound host and slot ([#336](https://github.com/agentic-software-engineers/o3s/issues/336)) ([d6670ea](https://github.com/agentic-software-engineers/o3s/commit/d6670eaad07e3e7d5f1e3e27c553f73101cc7fa2))
* **relay:** carry the cage's connections over vsock ([#461](https://github.com/agentic-software-engineers/o3s/issues/461)) ([c9cc06b](https://github.com/agentic-software-engineers/o3s/commit/c9cc06b1a5406eadcb7ae8245230ae7046780e05))
* **relay:** carry the cage's connections to o3s over one transport ([#332](https://github.com/agentic-software-engineers/o3s/issues/332)) ([4edad6e](https://github.com/agentic-software-engineers/o3s/commit/4edad6e765b23e2ea8a84e58cae3fa1694a47f36))
* **relay:** serve a VM's cage from the host over vsock ([#488](https://github.com/agentic-software-engineers/o3s/issues/488)) ([2ac8ca6](https://github.com/agentic-software-engineers/o3s/commit/2ac8ca6ef2a269a89b502059f0c30974bfcab22e))
* **relay:** serve the VM's services on vsock ports 2411 to 2413 ([#467](https://github.com/agentic-software-engineers/o3s/issues/467)) ([c2a33d8](https://github.com/agentic-software-engineers/o3s/commit/c2a33d806ab2ddb0076c5b347f1e592432b89f0c))
* **vm:** build and publish the base image for arm64 ([#538](https://github.com/agentic-software-engineers/o3s/issues/538)) ([c04caff](https://github.com/agentic-software-engineers/o3s/commit/c04caffa41cb98350d0bc87010cdedf6e63179a5))
* **vm:** build the home's base image in CI ([#462](https://github.com/agentic-software-engineers/o3s/issues/462)) ([f831f3d](https://github.com/agentic-software-engineers/o3s/commit/f831f3d8f4469f86bdfe075c79f17624f7af5a84))
* **vm:** keep a home's data on a disk of its own ([#499](https://github.com/agentic-software-engineers/o3s/issues/499)) ([e487835](https://github.com/agentic-software-engineers/o3s/commit/e48783526b80388c3fda017f698c32c5070a30bd))
* **vm:** push a VM home's files into its VM ([#548](https://github.com/agentic-software-engineers/o3s/issues/548)) ([f63f303](https://github.com/agentic-software-engineers/o3s/commit/f63f303a957ff3925f489f440ecc9439df53b7e9))
* **vm:** reach the home's VM over SSH on vsock ([#478](https://github.com/agentic-software-engineers/o3s/issues/478)) ([38d46be](https://github.com/agentic-software-engineers/o3s/commit/38d46be6732ea283b290bc6ae3a6998a01ce313a))
* **vm:** report the guest's out-of-memory events to o3s ([#537](https://github.com/agentic-software-engineers/o3s/issues/537)) ([300f901](https://github.com/agentic-software-engineers/o3s/commit/300f901e25d560eb517f91a5652b40b67c7a4069))
* **vm:** run the home's VM in Cloud Hypervisor with vsock alone ([#475](https://github.com/agentic-software-engineers/o3s/issues/475)) ([1a99501](https://github.com/agentic-software-engineers/o3s/commit/1a99501f7625b83a7c1f8e15616a581a69e64187))
* **vm:** ship Sysbox in the home's VM ([#405](https://github.com/agentic-software-engineers/o3s/issues/405)) ([83758f5](https://github.com/agentic-software-engineers/o3s/commit/83758f5aec096434b3e9a097c88bc0eb9cdc5285))
* **vm:** start the home's VM on macOS with no network device ([#541](https://github.com/agentic-software-engineers/o3s/issues/541)) ([5a1d1f7](https://github.com/agentic-software-engineers/o3s/commit/5a1d1f701cf489e608ca27f8c8d0e83a4e6cf179))
* **vm:** start the home's VM on Windows with no network device ([#549](https://github.com/agentic-software-engineers/o3s/issues/549)) ([3f06d5d](https://github.com/agentic-software-engineers/o3s/commit/3f06d5d128f8855fc435abb883a830a2b9c22729))


### Bug Fixes

* **cage:** deliver the shutdown answer before the control socket closes ([#379](https://github.com/agentic-software-engineers/o3s/issues/379)) ([479e860](https://github.com/agentic-software-engineers/o3s/commit/479e8603d39038b0e0e6415fed2e2f681459aa76))
* **cage:** leave the home's own config keys out of the stack's digest ([#582](https://github.com/agentic-software-engineers/o3s/issues/582)) ([33f0188](https://github.com/agentic-software-engineers/o3s/commit/33f018876456716afdc733eb309b376fe9765936))
* **cage:** pin the cage image's first build ([#512](https://github.com/agentic-software-engineers/o3s/issues/512)) ([5720ca9](https://github.com/agentic-software-engineers/o3s/commit/5720ca988b1c0de0cd11d68679a2d458b289ce19))
* **cage:** read whether the cage runs from its own state ([#389](https://github.com/agentic-software-engineers/o3s/issues/389)) ([e1fd65d](https://github.com/agentic-software-engineers/o3s/commit/e1fd65d364f2a4d4024fe867c91e598dea41e4f9))
* **cage:** start a new host process once the old one lets go of the home ([#391](https://github.com/agentic-software-engineers/o3s/issues/391)) ([58e1c6c](https://github.com/agentic-software-engineers/o3s/commit/58e1c6c77660ed212c18fdfabb4177b939359226))
* **cli:** name a running host process after a change to the home ([#546](https://github.com/agentic-software-engineers/o3s/issues/546)) ([31a41fd](https://github.com/agentic-software-engineers/o3s/commit/31a41fd4fc93b13588f4873c5b95f391d58f38bd))
* **cli:** update o3s with the binary of its own system ([#556](https://github.com/agentic-software-engineers/o3s/issues/556)) ([f83ec61](https://github.com/agentic-software-engineers/o3s/commit/f83ec61347f020968a9640e2b604bde79004fdf5))
* **deps:** move the terminal emulator to its successor module ([#509](https://github.com/agentic-software-engineers/o3s/issues/509)) ([0c5178f](https://github.com/agentic-software-engineers/o3s/commit/0c5178fefeeb290b0d2b92244bcdeb11009dbaf2))
* **deps:** pin docker/dockerfile docker tag to 572cebb ([#503](https://github.com/agentic-software-engineers/o3s/issues/503)) ([2f1bc8e](https://github.com/agentic-software-engineers/o3s/commit/2f1bc8e94e813057c486ff7f2b3a66e022b8d86d))
* **deps:** update digests ([#470](https://github.com/agentic-software-engineers/o3s/issues/470)) ([b6f8ffd](https://github.com/agentic-software-engineers/o3s/commit/b6f8ffd6a7aacab81584bcf202cf2c32ef8314ed))
* **deps:** update ghcr.io/mitmproxy/mitmproxy docker tag to v12.3.1 ([#359](https://github.com/agentic-software-engineers/o3s/issues/359)) ([d994d6c](https://github.com/agentic-software-engineers/o3s/commit/d994d6c3649a9f77d636d0c80f7b90de316af07a))
* **deps:** update github.com/tailscale/hujson digest to 91791f5 ([#599](https://github.com/agentic-software-engineers/o3s/issues/599)) ([804a756](https://github.com/agentic-software-engineers/o3s/commit/804a756e9e3ebecbb4a902e802c5ed8d2702a537))
* **deps:** update go modules (minor) ([#360](https://github.com/agentic-software-engineers/o3s/issues/360)) ([14a0113](https://github.com/agentic-software-engineers/o3s/commit/14a0113e3df3132d6bde1ea7520b9249a2984aa4))
* **deps:** update go modules (minor) ([#408](https://github.com/agentic-software-engineers/o3s/issues/408)) ([04ab7e1](https://github.com/agentic-software-engineers/o3s/commit/04ab7e1117eec41713362049fd85f55881bde5e7))
* **deps:** update go modules (patch) ([#355](https://github.com/agentic-software-engineers/o3s/issues/355)) ([60a080e](https://github.com/agentic-software-engineers/o3s/commit/60a080eba9a1ad33c34a67721a4f7d3e51c3e553))
* **deps:** update go modules (patch) ([#482](https://github.com/agentic-software-engineers/o3s/issues/482)) ([beab93e](https://github.com/agentic-software-engineers/o3s/commit/beab93e1204160e8ba502cd51bc6ab991fb770cc))
* **deps:** update golang:1.27-alpine docker digest to 116c17d ([#575](https://github.com/agentic-software-engineers/o3s/issues/575)) ([22474a0](https://github.com/agentic-software-engineers/o3s/commit/22474a0d6be69a8cbf19a88ce3075d81179ba9d4))
* **deps:** update golang:1.27-alpine docker digest to cf2fc05 ([#521](https://github.com/agentic-software-engineers/o3s/issues/521)) ([12c34a7](https://github.com/agentic-software-engineers/o3s/commit/12c34a7c160bb9d13c2b63c7aa84c8e18bd63ac4))
* **deps:** update module charm.land/bubbles/v2 to v2.2.2 ([#380](https://github.com/agentic-software-engineers/o3s/issues/380)) ([b41ede9](https://github.com/agentic-software-engineers/o3s/commit/b41ede92d1694832c418520ad487ecf4b20ad3a4))
* **deps:** update module charm.land/bubbletea/v2 to v2.1.3 ([#395](https://github.com/agentic-software-engineers/o3s/issues/395)) ([97a781d](https://github.com/agentic-software-engineers/o3s/commit/97a781d9ce870df5ea86c73fc91f1cf20f4eca35))
* **deps:** update module github.com/diskfs/go-diskfs to v1.9.5 ([#576](https://github.com/agentic-software-engineers/o3s/issues/576)) ([da9c342](https://github.com/agentic-software-engineers/o3s/commit/da9c342a4b29742fb04da486ad8f1d98b1cedde2))
* **deps:** update module golang.org/x/crypto to v0.60.0 ([#518](https://github.com/agentic-software-engineers/o3s/issues/518)) ([954770e](https://github.com/agentic-software-engineers/o3s/commit/954770e763e7f87f7d4a967084fe181861a0e953))
* **deps:** update module golang.org/x/net to v0.64.0 [security] ([#563](https://github.com/agentic-software-engineers/o3s/issues/563)) ([0617eef](https://github.com/agentic-software-engineers/o3s/commit/0617eef22d9067d52058590beb3fc408f0adc4f7))
* **deps:** update module golang.org/x/sys to v0.51.0 ([#523](https://github.com/agentic-software-engineers/o3s/issues/523)) ([2861be2](https://github.com/agentic-software-engineers/o3s/commit/2861be2a0abe5fc532b5fa48b87e8785eea6dcce))
* **deps:** update module google.golang.org/grpc to v1.83.1 [security] ([#446](https://github.com/agentic-software-engineers/o3s/issues/446)) ([de05ebe](https://github.com/agentic-software-engineers/o3s/commit/de05ebe90daf79cb6e10a7c76feac8a9c8eaf515))
* **deps:** update module google.golang.org/grpc to v1.83.2 [security] ([#469](https://github.com/agentic-software-engineers/o3s/issues/469)) ([bfc2710](https://github.com/agentic-software-engineers/o3s/commit/bfc2710eebca756981e9f747419791319d977eeb))
* **deps:** update ubuntu:24.04 docker digest to 562111b ([#376](https://github.com/agentic-software-engineers/o3s/issues/376)) ([bc62010](https://github.com/agentic-software-engineers/o3s/commit/bc620107ed523663e5a6cc13a743ef8d64c46a78))
* **deps:** update ubuntu:26.04 docker digest to a8417de ([#479](https://github.com/agentic-software-engineers/o3s/issues/479)) ([83a2f10](https://github.com/agentic-software-engineers/o3s/commit/83a2f10694366f90449145dea9c8918b4a4ee6bf))
* **proxy:** hold a rule from the moment it is written ([#498](https://github.com/agentic-software-engineers/o3s/issues/498)) ([6c5a731](https://github.com/agentic-software-engineers/o3s/commit/6c5a731c158601f234297bb92d031373bf7da660))
* **proxy:** keep a host's certificate within its CA's time ([#457](https://github.com/agentic-software-engineers/o3s/issues/457)) ([e079795](https://github.com/agentic-software-engineers/o3s/commit/e079795ece1638116d0932aaae1d34422e6c080d))
* **proxy:** learn a refusal from a hang-up after the handshake ([#473](https://github.com/agentic-software-engineers/o3s/issues/473)) ([83ee294](https://github.com/agentic-software-engineers/o3s/commit/83ee29462d3c6376648a4701b5656da175cc5642))
* **proxy:** let a blocked entry be removed and name what a range opens ([#568](https://github.com/agentic-software-engineers/o3s/issues/568)) ([733e60d](https://github.com/agentic-software-engineers/o3s/commit/733e60d2f2509738b0a164d29751ee85e42d254a))
* **proxy:** read a client's refusal of the certificate sent in the clear ([#445](https://github.com/agentic-software-engineers/o3s/issues/445)) ([e35abb0](https://github.com/agentic-software-engineers/o3s/commit/e35abb0a4e1ca8830b7e4d06bebd065e45ae28c6))
* **proxy:** start the proxy's CA as far back as its certificates ([#458](https://github.com/agentic-software-engineers/o3s/issues/458)) ([63d8a94](https://github.com/agentic-software-engineers/o3s/commit/63d8a94388e4e96478c7c3b390f4317c890f36ba))
* **relay:** answer on the control socket once every socket listens ([#524](https://github.com/agentic-software-engineers/o3s/issues/524)) ([227ace1](https://github.com/agentic-software-engineers/o3s/commit/227ace1da1af1239d8b445921c2334ce98c41cc3))
* **repo:** keep built binaries out of the repository ([#397](https://github.com/agentic-software-engineers/o3s/issues/397)) ([da40d66](https://github.com/agentic-software-engineers/o3s/commit/da40d66b3e81070e6dc22c22b935182815120da4))
* **vm:** answer SSH over vsock on every hypervisor ([#589](https://github.com/agentic-software-engineers/o3s/issues/589)) ([6a6401a](https://github.com/agentic-software-engineers/o3s/commit/6a6401aa94d861dd0b89c72cffbd17e98b654902))
* **vm:** check the guest once per probe try and let Lima repeat it ([#532](https://github.com/agentic-software-engineers/o3s/issues/532)) ([185c9dd](https://github.com/agentic-software-engineers/o3s/commit/185c9ddf0297766f8ea14ea765076dd5dda9f733))
* **vm:** count the VM ready once its container runtime is up ([#497](https://github.com/agentic-software-engineers/o3s/issues/497)) ([2b9a597](https://github.com/agentic-software-engineers/o3s/commit/2b9a597ed185ceaf2be809b595bd7fc116b1e751))
* **vm:** emulate a named CPU model for the arm64 image build ([#585](https://github.com/agentic-software-engineers/o3s/issues/585)) ([074216a](https://github.com/agentic-software-engineers/o3s/commit/074216a82e978396ffe24d1997f1262765baa7f5))
* **vm:** fit the VM and the cage to the machine they run on ([#491](https://github.com/agentic-software-engineers/o3s/issues/491)) ([ea967ce](https://github.com/agentic-software-engineers/o3s/commit/ea967ce54666787c87a5d72f9dd0d6e4a162ae5e))
* **vm:** keep Sysbox waiting while its filesystem service restarts ([#567](https://github.com/agentic-software-engineers/o3s/issues/567)) ([cb1f7e3](https://github.com/agentic-software-engineers/o3s/commit/cb1f7e363a82f11955736b69e560458a9ddc368f))
* **vm:** read the HCS states in the codes computecore hands back ([#587](https://github.com/agentic-software-engineers/o3s/issues/587)) ([9f46273](https://github.com/agentic-software-engineers/o3s/commit/9f462732559b514aaa9457eaca17ae4631f56718))
* **vm:** start Sysbox's filesystem service again when its start fails ([#559](https://github.com/agentic-software-engineers/o3s/issues/559)) ([464ce42](https://github.com/agentic-software-engineers/o3s/commit/464ce42dee03b0e81135b37cc4df8e7d7baedcd3))


### Code Refactoring

* **proxy:** name the CA's files for o3s alone ([#459](https://github.com/agentic-software-engineers/o3s/issues/459)) ([e1e1beb](https://github.com/agentic-software-engineers/o3s/commit/e1e1beb0329f96f544cb844839fb04657c50eb26))

## [0.8.2](https://github.com/hansehart/o3s/compare/v0.8.1...v0.8.2) (2026-11-19)


### ⚠ BREAKING CHANGES

* **cage:** drop the docker socket shared with the host ([#312](https://github.com/hansehart/o3s/issues/312))

### Features

* **cage:** drop the docker socket shared with the host ([#312](https://github.com/hansehart/o3s/issues/312)) ([4f037d5](https://github.com/hansehart/o3s/commit/4f037d512b93b0e77818b1f3619beedab03579c8))
* **cage:** reach the gateway without NET_ADMIN ([#309](https://github.com/hansehart/o3s/issues/309)) ([3420ee7](https://github.com/hansehart/o3s/commit/3420ee74a6b8d95dbe13772f4247a9a89624f794))
* **cli:** show a feature's options in one view, one line per offer ([#303](https://github.com/hansehart/o3s/issues/303)) ([88d7e9a](https://github.com/hansehart/o3s/commit/88d7e9aaba3309fe7532fa9a4ea5b78d1dd69030))
* **gateway:** answer on the cage network's route address ([#306](https://github.com/hansehart/o3s/issues/306)) ([ab367c2](https://github.com/hansehart/o3s/commit/ab367c27604227959730524fc0ffe7cec57fd52e))


### Bug Fixes

* **cage:** close the profile's procfs and thermal throttle gaps ([#313](https://github.com/hansehart/o3s/issues/313)) ([15bc47c](https://github.com/hansehart/o3s/commit/15bc47c44eae7539f89e4fabe6573f5fd5a66864))
* **cli:** polish the firewall, feature, cage, init and update flows ([#302](https://github.com/hansehart/o3s/issues/302)) ([02b5fd0](https://github.com/hansehart/o3s/commit/02b5fd02731d613e27639b3201989f21dd834364))
* **cli:** round out the feature, store, cage, project and init dialogs ([#315](https://github.com/hansehart/o3s/issues/315)) ([c31bdbe](https://github.com/hansehart/o3s/commit/c31bdbe328ac6ff2212caf151631ef9bf9252c02))
* **cli:** round out the firewall and secret dialogs ([#314](https://github.com/hansehart/o3s/issues/314)) ([6f0b957](https://github.com/hansehart/o3s/commit/6f0b957aacf836214fea0267084e5f44f4006b4b))
* **cli:** settle how the menu behaves around a change ([#318](https://github.com/hansehart/o3s/issues/318)) ([3a70182](https://github.com/hansehart/o3s/commit/3a701826259fbf59b918f3d8b907f1730fada975))
* **deps:** update ubuntu:24.04 docker digest to 73b9993 ([#299](https://github.com/hansehart/o3s/issues/299)) ([9eb4453](https://github.com/hansehart/o3s/commit/9eb44531dc35ed53a29d6cf0cf10d7717da69816))

## [0.8.1](https://github.com/hansehart/o3s/compare/v0.8.0...v0.8.1) (2026-11-19)


### Bug Fixes

* **cli:** make init and the home's VM read clearly, and label the views ([#297](https://github.com/hansehart/o3s/issues/297)) ([43fccd5](https://github.com/hansehart/o3s/commit/43fccd5354cd6d28c89b7fd9422fceb65bc241d6))

## [0.8.0](https://github.com/hansehart/o3s/compare/v0.8.0-rc.1...v0.8.0) (2026-11-19)


### ⚠ BREAKING CHANGES

* **cli:** make the home inside its VM by default and run it from cage ([#294](https://github.com/hansehart/o3s/issues/294))

### Features

* **cli:** make the home inside its VM by default and run it from cage ([#294](https://github.com/hansehart/o3s/issues/294)) ([e536e7e](https://github.com/hansehart/o3s/commit/e536e7e59847938791f2865254d4740110cc8e22))

## [0.8.0-rc.1](https://github.com/hansehart/o3s/compare/v0.7.6-rc.2...v0.8.0-rc.1) (2026-11-19)


### ⚠ BREAKING CHANGES

* **cli:** open every group as a view and act on several names at once ([#292](https://github.com/hansehart/o3s/issues/292))

### Features

* **cli:** make the home inside its VM with o3s init --preview ([#264](https://github.com/hansehart/o3s/issues/264)) ([c7b342c](https://github.com/hansehart/o3s/commit/c7b342c74d3f264406a5985e7f5d5fdd3b904460))
* **cli:** open every group as a view and act on several names at once ([#292](https://github.com/hansehart/o3s/issues/292)) ([5bed122](https://github.com/hansehart/o3s/commit/5bed122976cd6c047f70024bf42e334ab4471b95))
* **repo:** install o3s and Lima on Linux and macOS with install.sh ([#268](https://github.com/hansehart/o3s/issues/268)) ([57c4f20](https://github.com/hansehart/o3s/commit/57c4f203b78da3d67f3fd87cf3b1a1f2120dbf2d))


### Bug Fixes

* **deps:** update module charm.land/lipgloss/v2 to v2.1.1 ([#288](https://github.com/hansehart/o3s/issues/288)) ([c1a3561](https://github.com/hansehart/o3s/commit/c1a35618ef267938a11bf544486b3e17693ac7cb))
* **deps:** update module github.com/klauspost/compress to v1.20.2 [security] ([#290](https://github.com/hansehart/o3s/issues/290)) ([205f47b](https://github.com/hansehart/o3s/commit/205f47b9c6918d3880a342c5f219e420d846f582))
* **repo:** release every dependency update that ships ([#287](https://github.com/hansehart/o3s/issues/287)) ([0450385](https://github.com/hansehart/o3s/commit/0450385a0785ee4f28725daa895536d3e40c8438))


### Code Refactoring

* **cli:** word the hosts, secrets and counts from one source ([#293](https://github.com/hansehart/o3s/issues/293)) ([00d5951](https://github.com/hansehart/o3s/commit/00d59510cd50fb14bcb7934e84ea2942912b5fcb))

## [0.7.6-rc.2](https://github.com/hansehart/o3s/compare/v0.7.6-rc.1...v0.7.6-rc.2) (2026-11-18)


### Features

* **cli:** set a feature's options when adding it ([#277](https://github.com/hansehart/o3s/issues/277)) ([69c8cfe](https://github.com/hansehart/o3s/commit/69c8cfef43f8892bee4f1c1b7ec145d1a694a087))


### Bug Fixes

* **cli:** keep the confirmation in view beside a summary ([#283](https://github.com/hansehart/o3s/issues/283)) ([f7b8377](https://github.com/hansehart/o3s/commit/f7b83779d9d37428dbb42f0ec1fd0a560a6ab872))
* **cli:** keep the menu's output whole and its failures named ([#275](https://github.com/hansehart/o3s/issues/275)) ([e26dd31](https://github.com/hansehart/o3s/commit/e26dd31acfa8e47c14ff4525bec385c7dbc060d5))
* **cli:** open o3s cage ide over SSH ([#285](https://github.com/hansehart/o3s/issues/285)) ([fbfe0eb](https://github.com/hansehart/o3s/commit/fbfe0eb71266f80ea59958c5aeb11e13bbcb9d9b))
* **repo:** decide installs and updates by the checksum alone ([#267](https://github.com/hansehart/o3s/issues/267)) ([2cf8d0b](https://github.com/hansehart/o3s/commit/2cf8d0bd2dad7e04ecf82a985d87822afe4fb295))

## [0.7.6-rc.1](https://github.com/hansehart/o3s/compare/v0.7.5...v0.7.6-rc.1) (2026-11-16)


### Features

* **cli:** add, remove and list projects with o3s project ([#256](https://github.com/hansehart/o3s/issues/256)) ([fa6ea6c](https://github.com/hansehart/o3s/commit/fa6ea6cd8dff7aae3fa30f389856915339314eb7))
* **cli:** lay out projects by host, owner and name ([#258](https://github.com/hansehart/o3s/issues/258)) ([99ea433](https://github.com/hansehart/o3s/commit/99ea4337851c05559e3c0220132b65f7e2d52263))
* **cli:** run the home's VM with o3s vm start, shell, stop, rm ([#259](https://github.com/hansehart/o3s/issues/259)) ([05f055e](https://github.com/hansehart/o3s/commit/05f055e71448b726e46d9eab8cbb9f6aa2f4cb0a))
* **cli:** update each binary within its channel ([#248](https://github.com/hansehart/o3s/issues/248)) ([4c732a3](https://github.com/hansehart/o3s/commit/4c732a3b69415dd9532009a0bbcb97d49eb2302d))
* **repo:** let allow rules expire after a set time ([#265](https://github.com/hansehart/o3s/issues/265)) ([b1c722a](https://github.com/hansehart/o3s/commit/b1c722a156b0619cae3d4d7d3455dd94c0fd25c4))
* **repo:** release every merge to main as a release candidate ([#245](https://github.com/hansehart/o3s/issues/245)) ([91e4897](https://github.com/hansehart/o3s/commit/91e48974f7a98a51015b10b2c2aefe2a59654787))
* **repo:** show each host's traffic and the names the gateway blocked ([#262](https://github.com/hansehart/o3s/issues/262)) ([53114bd](https://github.com/hansehart/o3s/commit/53114bdb5b857a4e674d796c135139819135405f))


### Bug Fixes

* **cli:** point the AppArmor warning at the secure default ([#261](https://github.com/hansehart/o3s/issues/261)) ([82e428f](https://github.com/hansehart/o3s/commit/82e428f52fb7869e110830fe370f8fedc615537a))
* **cli:** refuse a cage without AppArmor unless the home opts out ([#252](https://github.com/hansehart/o3s/issues/252)) ([dc9347a](https://github.com/hansehart/o3s/commit/dc9347a918770aefe95c37ba5b0d9f072e33b2b2))
* **repo:** publish a release once its files are in place ([#251](https://github.com/hansehart/o3s/issues/251)) ([2a66c9e](https://github.com/hansehart/o3s/commit/2a66c9ef0755aeb7b4362e9e5638232d1cff836f))

## [0.7.5](https://github.com/hansehart/o3s/compare/v0.7.4...v0.7.5) (2026-11-15)


### Features

* **cli:** draw the menu as one app ([#241](https://github.com/hansehart/o3s/issues/241)) ([0e37d9e](https://github.com/hansehart/o3s/commit/0e37d9ec06603d1a2527b95965b7694880c5bc63))

## [0.7.4](https://github.com/hansehart/o3s/compare/v0.7.3...v0.7.4) (2026-11-13)


### Features

* **cli:** pin the stack's images by digest ([#233](https://github.com/hansehart/o3s/issues/233)) ([eb0dfff](https://github.com/hansehart/o3s/commit/eb0dfff1070fa8354bb291b5f2e6f2605723b05d))


### Bug Fixes

* **cli:** pull the gateway once per version ([#232](https://github.com/hansehart/o3s/issues/232)) ([f315bd2](https://github.com/hansehart/o3s/commit/f315bd2bc99340e5c9a8aebddabdc8ecd1e7bf33))

## [0.7.3](https://github.com/hansehart/o3s/compare/v0.7.2...v0.7.3) (2026-11-13)


### Features

* **cli:** keep the menu open in its own screen ([#230](https://github.com/hansehart/o3s/issues/230)) ([fbb2a7a](https://github.com/hansehart/o3s/commit/fbb2a7ab608819dc0381294f8e1d536e399d892e))

## [0.7.2](https://github.com/hansehart/o3s/compare/v0.7.1...v0.7.2) (2026-11-13)


### Features

* **cli:** add several features at once ([#228](https://github.com/hansehart/o3s/issues/228)) ([5a3b6b7](https://github.com/hansehart/o3s/commit/5a3b6b7be29fb4921fe6390233c9853bcc6ff42e))

## [0.7.1](https://github.com/hansehart/o3s/compare/v0.7.0...v0.7.1) (2026-11-13)


### Bug Fixes

* **repo:** install the devcontainer CLI on a bare home ([#226](https://github.com/hansehart/o3s/issues/226)) ([fbd4662](https://github.com/hansehart/o3s/commit/fbd466258688b282078189feadcd3a6334600047))

## [0.7.0](https://github.com/hansehart/o3s/compare/v0.6.6...v0.7.0) (2026-11-13)


### Features

* **gateway:** read the home's policy when it is mounted ([#183](https://github.com/hansehart/o3s/issues/183)) ([ba86b23](https://github.com/hansehart/o3s/commit/ba86b230b3f7f61e4176df9b76e1af01db4a6dbc))
* **repo:** allow, remove and list hosts with o3s firewall ([#182](https://github.com/hansehart/o3s/issues/182)) ([5d1ea5b](https://github.com/hansehart/o3s/commit/5d1ea5bb40eeb8fd10bf89eea0d42b62dbf18f7d))
* **repo:** bring a home up to date with o3s update ([#195](https://github.com/hansehart/o3s/issues/195)) ([6d7e883](https://github.com/hansehart/o3s/commit/6d7e883e385547e5b5ead4d32f620f9df6ae7dc8))
* **repo:** install o3s with curl and a checked script ([#204](https://github.com/hansehart/o3s/issues/204)) ([ee0067f](https://github.com/hansehart/o3s/commit/ee0067f54b274a6fbff8f093be1a32d6089b45d1))
* **repo:** keep what o3s makes in the XDG folders ([#209](https://github.com/hansehart/o3s/issues/209)) ([588d0e6](https://github.com/hansehart/o3s/commit/588d0e6ed637c2a45a37acb0f0ebc774e3a29d06))
* **repo:** lead through every dialog with a menu on bare o3s ([#196](https://github.com/hansehart/o3s/issues/196)) ([6e47924](https://github.com/hansehart/o3s/commit/6e47924d835edc85821c870dbea33a2e680e333d))
* **repo:** lead through the feature dialogs in the menu ([#199](https://github.com/hansehart/o3s/issues/199)) ([d91da69](https://github.com/hansehart/o3s/commit/d91da699c43f71786e58c43c9a2076b7224a9a3d))
* **repo:** make a folder into a home with o3s init ([#189](https://github.com/hansehart/o3s/issues/189)) ([50a2263](https://github.com/hansehart/o3s/commit/50a226374200aba6e71a3f3a3dcb15a1958d8056))
* **repo:** manage the cage's features with o3s feature ([#194](https://github.com/hansehart/o3s/issues/194)) ([3266c8d](https://github.com/hansehart/o3s/commit/3266c8d826cd693a65e3a21301ecdaff25c5cdd0))
* **repo:** manage the feature stores with o3s store ([#193](https://github.com/hansehart/o3s/issues/193)) ([ae25f84](https://github.com/hansehart/o3s/commit/ae25f8456d56249390e1afb24276b31bf7f740c3))
* **repo:** open the cage in VS Code or a shell ([#221](https://github.com/hansehart/o3s/issues/221)) ([5ff3793](https://github.com/hansehart/o3s/commit/5ff37938bc443b715e30eb54f7a47b3baa084d87))
* **repo:** prepare the host with o3s init on every start ([#208](https://github.com/hansehart/o3s/issues/208)) ([e2e7305](https://github.com/hansehart/o3s/commit/e2e73056c045795972140635aec65025509a831b))
* **repo:** publish the o3s binaries with every release ([#200](https://github.com/hansehart/o3s/issues/200)) ([c3e1b7c](https://github.com/hansehart/o3s/commit/c3e1b7cd7aa05ef665104a24feddc0aeb3c6d2af))
* **repo:** run the stack on the home's o3s.json ([#187](https://github.com/hansehart/o3s/issues/187)) ([80d38ea](https://github.com/hansehart/o3s/commit/80d38eaefd757c8c1093d67832f0f34a0271875b))
* **repo:** ship the schema of o3s.json with every home ([#191](https://github.com/hansehart/o3s/issues/191)) ([22981ef](https://github.com/hansehart/o3s/commit/22981efb5869ce42eb88250d391c83cd204b0ac0))
* **repo:** store, remove and list secrets with o3s secret ([#188](https://github.com/hansehart/o3s/issues/188)) ([0429977](https://github.com/hansehart/o3s/commit/042997728bae16d2bb90b1b27fb4616782a5819d))
* **repo:** update the binary and rebuild the cage with o3s update ([#205](https://github.com/hansehart/o3s/issues/205)) ([ba9e383](https://github.com/hansehart/o3s/commit/ba9e383bc254e7d231f828fd1ec6d2f4ac4d2325))


### Bug Fixes

* **gateway:** start on an empty policy ([#179](https://github.com/hansehart/o3s/issues/179)) ([0ceedb5](https://github.com/hansehart/o3s/commit/0ceedb57da0f051149c50e316225b725bd4cd713))
* **repo:** hold every entry of o3s.json to its rules on load ([#192](https://github.com/hansehart/o3s/issues/192)) ([9afa168](https://github.com/hansehart/o3s/commit/9afa168602dabe8860d7d1a9f32018c2d8a59ed9))
* **repo:** keep the host's secrets out of a home's cage ([#212](https://github.com/hansehart/o3s/issues/212)) ([bb58afa](https://github.com/hansehart/o3s/commit/bb58afa20f850a7848ba3453dbdb709f6861d57d))
* **repo:** point a new home at o3s cage ide ([#224](https://github.com/hansehart/o3s/issues/224)) ([f58bc5e](https://github.com/hansehart/o3s/commit/f58bc5eef5093018d0786121e652755ba862bfb6))
* **repo:** smooth the menu's output and the host rule ([#213](https://github.com/hansehart/o3s/issues/213)) ([37b95aa](https://github.com/hansehart/o3s/commit/37b95aae1c9c9e891b732b60887a571fadb00eec))


### Reverts

* **repo:** take the release scope back out ([c0678c3](https://github.com/hansehart/o3s/commit/c0678c39da42ff65702b4c20702ab1db3980b94a))
