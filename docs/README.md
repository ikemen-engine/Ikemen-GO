# Ikemen GO documentation

This folder documents what Ikemen GO adds to or changes from M.U.G.E.N. For features inherited unchanged from M.U.G.E.N, see Elecbyte's [M.U.G.E.N 1.1 documentation](https://www.elecbyte.com/mugendocs-11b1/mugen.html).

The same pages are published to the [wiki](https://github.com/ikemen-engine/Ikemen-GO/wiki), and [ikemen-merged-docs](https://potsmugen.github.io/ikemen-merged-docs/) combines them with the M.U.G.E.N docs into one reference.

## Getting started

| Page | Contents |
|---|---|
| [Building, Installing and Distributing](pages/Building,-Installing-and-Distributing.md) | Downloads, building from source, installing M.U.G.E.N content, distributing a game |
| [Updating to 1.0](pages/Updating-to-1.0.md) | Changes that affect content made for earlier versions |
| [Miscellaneous info](pages/Miscellaneous-info.md) | Common files, game modes, global states, input, netplay, other systems |

## Character and state reference

| Page | Contents |
|---|---|
| [State controllers (new)](pages/State-controllers-(new).md) | State controllers that do not exist in M.U.G.E.N |
| [State controllers (changed)](pages/State-controllers-(changed).md) | New or changed parameters of M.U.G.E.N state controllers |
| [Triggers (new)](pages/Triggers-(new).md) | Triggers and redirections that do not exist in M.U.G.E.N |
| [Triggers (changed)](pages/Triggers-(changed).md) | M.U.G.E.N triggers and redirections with new or changed behavior |
| [Character features](pages/Character-features.md) | New `.def`, `.cns`, `.air` and `.cmd` features |
| [ZSS](pages/ZSS.md) | Zantei State Script, an alternative syntax for states |

## Stages, motifs and other content

| Page | Contents |
|---|---|
| [Stage features](pages/Stage-features.md) | New stage `.def` features |
| [Background features](pages/Background-features.md) | New background elements and BGCtrl controllers |
| [3D model features](pages/3D-Model-features.md) | glTF models in stages |
| [Screenpack features](pages/Screenpack-features.md) | New screenpack (`system.def`) features |
| [Lifebar features](pages/Lifebar-features.md) | New lifebar (`fight.def`) features |
| [Storyboard features](pages/Storyboard-features.md) | New storyboard features |
| [Lua](pages/Lua.md) | Lua scripting: arcade paths, external modules, engine functions |

## Contributing to the docs

Documentation changes go in the same pull request as the code change. See [EDITING.md](EDITING.md) for the page format and the checks that run on pull requests.
