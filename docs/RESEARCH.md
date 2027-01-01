# Research Institute

> Historical implementation notes. For current native clients, supported services and upgrades use the [LifeOS handbook](index.html) and [upgrade guide](upgrade.md). The web portal handles sign-in and downloads only.

Open Research from the app library, then choose Collections. Import a `.lifeos-research` archive. Review the proposed changes, missing metadata, exclusions, report and storage impact. Choose **Approve and publish** to make the revision searchable. Keep the previous revision for comparison and rollback. You can download each published archive and export your personal notebook separately. Both exports contain private, readable data. Store them securely.

Use `backend/contracts/research/example.lifeos-research` to explore two fictional papers. Search for `ZQTI` or `مؤشر حرارة الربع`. Select Compare on both results. Open a claim to jump to the original on page two. The example illustrates contradictory findings and missing bibliographic information. It does not describe real research. Import `revision-2.lifeos-research` to review a correction. Use **Use this revision** on the original to roll back. Rebuild index reads the stored archive with no external lookup.

## Preparing an archive

Preparation happens outside LifeOS. An ingestion tool needs only copies of the publications. Do not include credentials. Treat source text and metadata as untrusted. Inventory every input, record extraction failures, preserve the original, identify the edition and verify the page mapping. Use OCR only when needed. Mark uncertain passages. Never infer missing identifiers, results or pagination. Use short, faithful passages and explicit page anchors for claims. Label interpretations and examples. Include uncertainties, units, study design, limitations, contradictory results and cited sources that were unavailable. A reviewer should check the evidence against the original before publication.

The archive is a ZIP with `manifest.json`, regular files under `sources/` and eight UTF-8 JSON Lines files under `records/`. Use the schemas in `backend/contracts/research`. Each schema except the manifest describes one line. Include empty record files and a zero count for unused types. Each file except the manifest must appear once in the manifest with exact path, byte count and lowercase SHA-256 hex. The generated examples and generator in `backend/tools/research_example.py` show the complete layout. Python is only needed for regenerating examples.

- The schema name is `lifeos.research/1`. Keep the package ID stable and increase its positive integer revision for each replacement. IDs use up to 80 ASCII letters, digits, underscores or hyphens. Use unique record IDs across the package and preserve them across revisions.
- Documents reference one original each. Supply UTF-8 text with form feeds between pages or a static, flattened PDF with conventional cross-reference tables, explicit page objects and no attachments, encryption, object streams, scripts or external actions. The structural check is conservative and may reject valid PDFs. It cannot verify scholarly accuracy, rendering or the fidelity of transcribed passages. Never open an untrusted original outside an isolated reader.
- Author IDs, claim sources, passage IDs, exhibit anchors, edges and internal citation targets must resolve. Use an empty citation target for unavailable material. Page numbers are one-based file indexes. Optional printed labels are separate. Supply a four-value normalized bounding box when available. Term definitions come from preparation and carry anchors for each defining paper. Claims reference anchors from their own source. Use supports, contradicts, qualifies or cites and a written rationale. Provenance is reported, synthesis or illustration.
- Use the prep report to account for omitted or unreadable inputs. The review lists exact duplicate originals, invalid page ranges, lack of passages, missing metadata and page label mismatches. Fix mandatory reference errors in the source package. Excluded papers stay out of search. Correcting prepared text requires a revised package. Personal correction entries stay private.
- The maximum archive is 256 MiB, with 512 MiB expanded, 48 MiB per file, 24 MiB of record data, 2 MiB of linked records per paper, 500 documents and 100 stored archives per user. Quotas also apply. For a large library split papers into smaller independent batches. Choose the same archive to resume an interrupted transfer. Approval and indexing run in one transaction, so interrupted indexing restarts from the preview. The previous generation stays available until commit. A single heavy operation runs at a time per service instance.

## Search and notes

Search is lexical. The PostgreSQL GIN index uses per-member keyed tokens, including three-character prefix candidates. Exact phrase and exclusion checks run against decrypted normalized projections. Put a phrase in double quotes, prefix an excluded word with a minus, or add an asterisk after at least three characters. For a single query word the term dictionary also accepts one spelling edit or adjacent transposition for aliases of at least four characters. Arabic vowel marks and selected letter variants are normalized. No paid inference is called. As with other keyed indexes, repeated tokens and approximate document sizes can be inferred from the index.

Results link to stored source passages. Source text, externally prepared analysis and personal notes have separate views. Compare up to four sources. Citation exports are plain text or BibTeX, using the supplied author strings. Check style and missing metadata before publication. Search exports are capped at 500 sources or 4 MiB. Notebook entries are limited to 500 within a single encrypted 1 MiB record. Keep package backups as well as notebook exports. Restoring merges new entry IDs without replacing existing notes. A changed digest requires checking the passage again.

The hundred-document fixture includes an unreadable PDF, an exact duplicate, flagged OCR and a label mismatch. The invalid digest and reused revision fixtures demonstrate independent failure paths.

## Term timelines

Enter an indexed term or an exact alias in Explore. Each collection keeps its own prepared definition and timeline. Arabic and English normalization applies. A spelling suggestion can return papers but never supplies a definition by itself. Author and publication links open chronological searches.

Expand a claim to see its provenance, review label, rationale and link to the original passage. Evidence labels count the claims listed in this overview. Citing the same experiment multiple times does not establish independent replication. Figures and equations appear when they share a passage with a definition or one of its claims. Related terms share a claim.

Timelines reflect the active revision and search filters. Narrow broad queries if more than eight definitions or 100 source entries match. Each source previews up to four claims and three exhibits. Open the paper for full statements and all anchors. Missing publication years appear last in term timelines.

## Compare paper revisions

When the preceding published collection is still available and includes this paper, choose **Changes** in the reader. The previous edition and current edition are matched by package, paper and record IDs. The view compares claims, passage text and positions, publication details, prepared analysis, author records, exhibits, references and terms. It shows eight changed records per page and reports whether the original file changed separately.

An edited record shows only the fields that changed. Links lead to the current edition. Removed records have no source links. Renaming a record ID produces a removal and an addition. These differences describe the indexed records. They cannot determine whether an edit changes a finding or identify changes to unindexed parts of the original.

## Citation map

In a paper, open **Citations**. **Cites** lists linked papers referenced by this work. **Cited by** follows those links in reverse. Counts group references to the same linked paper. **Unavailable** lists individual bibliographic records with no usable original. The map only follows papers in the active collection. It does not fetch documents from other services.

Choose **Explore links** to inspect the next paper without leaving the current one. Collapse a branch or change direction at any level. A repeated paper is marked in the trail. Open a paper directly to start a new trail after five levels. The map shows ten links at a time. Expand **Reference records and evidence links** to inspect the current paper's full records and rationales.

Search excerpts highlight the original words matched in a stored passage, including Arabic text with vowel marks, phrase punctuation and complete words for prefix matches. Metadata-only matches can show an excerpt without highlights.
