# cleancore

Which SAP objects are released for ABAP Cloud, their Clean Core level, and what replaces the others. It is behind `SAP(action="analyze")` with type `released_api`, `released_search` and `released_check`.

`data.tsv.gz` holds SAP's lists from the [Cloudification Repository](https://github.com/SAP/abap-atc-cr-cv-s4hc) (Copyright SAP SE or an SAP affiliate company and contributors, Apache-2.0), repacked: the thirteen files of `Datasets`, fields that are not used left out, equal statements stored once.

The idea of offering these lists to an agent comes from [ROSA](https://github.com/ClementRingot/ROSA) (MIT). No code of it is used.

To update: download the files named in `Datasets` into a folder, then from the repository root

```bash
go run ./pkg/cleancore/gen <folder> <date of SAP's last commit, yyyy-mm-dd>
```

A new S/4HANA version is a new line at the end of `Datasets`, a new `Latest`, and its `S4CORE` release in `releaseOfComponents`.
