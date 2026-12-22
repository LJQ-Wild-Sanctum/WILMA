# Findings from the supplied Prop Manager and Scene Manager 1.0

This comparison uses the READMEs packaged in the two provided ZIPs. Their Windows EXEs were not run; app-specific source was not included in those READMEs. Documented features are not treated as proof of their actual correctness or performance.

| Useful idea | WILMA 0.6.0 response |
| --- | --- |
| One-click access to a save’s asset folder | Added buttons based on the save’s actual indexed asset references, including multiple imported packs. |
| Numeric name ordering | Added natural name sorting so 2 sorts before 10. |
| Older scene worlds | Added OldWildLifeMap and FisherVillage alongside the existing two worlds; roots remain protected and moves stay within one map. |
| Ignore hair-fix manifests in the prop browser | `.hairfix.json` files are no longer displayed as separate prop creations. |
| Simple, focused management actions | Added visible folder tools for whole-tree move, rename and recoverable deletion; real internal dragging is tested. |
| Shared asset cleanup | Their READMEs advertise orphan-folder cleanup. WILMA retains its link reports and conservative install undo; it does not automatically delete CustomAssets by matching a scene’s filename. A dedicated unused-import deletion workflow needs full shared-dependency review, especially legacy saves and asset-to-asset links. |
| Direct package installation | WILMA already collects mixed packages, reviews folder targets and collisions, verifies payload CRCs, backs up explicit updates and supports undo. We kept review before changes. |

The supplied Scene Manager README says deleting a scene also removes its same-named CustomAssets folder. That is convenient but insufficient on its own to prove the assets are not shared. WILMA’s new folder deletion only affects the selected player folder; asset paths and contents remain protected.

The new launcher can include the game itself, these external managers or other apps, plus arbitrary HTTPS links and Discord browser/desktop preferences. External apps remain separately installed.
