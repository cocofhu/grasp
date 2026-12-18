# Module release review

The folder release requires a new database and isolated storage. Follow the
[deployment and rollback guide](folder-release.md) and check
[the module manifests](../../server/modules/), [architecture manifest](../../server/architecture.json)
and [public module guide](../content/guide/modules.md) together. The real backend smoke
test verifies refusal of an incompatible database before exercising first-run setup,
folder creation and request replay.

The [original module review and its historical fixtures](https://github.com/cocofhu/grasp/blob/35a03d24fefe910417acb4bdf86b3f4633d58dad/docs/dev/modules-release-review.md)
document the earlier same-database upgrade experiment for [Discussion #1466](https://github.com/cocofhu/grasp/discussions/1466).
