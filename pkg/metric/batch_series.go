package metric

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type batchSeriesGroupKey struct {
	resolution   time.Duration
	needDigest   bool
	alignedStart bool
}

type batchSeriesGroup struct {
	key         batchSeriesGroupKey
	metricNames map[string]struct{}
	fields      rollupReadFields
}

type seriesIdentity struct {
	metricName string
	entityID   string
	tagsHash   string
}

type seriesReadMeta struct {
	id         int64
	metricName string
	entityID   string
	tagsHash   string
	tagsJSON   string
	tags       map[string]string
}

type rollupRateSample struct {
	timestamp int64
	value     float64
}

type rollupRateSourceKey struct {
	entityID   string
	tagsHash   string
	labelsHash string
	bucket     int64
}

type rollupRateSource struct {
	meta   *seriesReadMeta
	lastTS int64
	value  float64
}

type rollupAggregateState struct {
	summary     *rollupBucket
	rateSamples []rollupRateSample
	tags        map[string]string
}

type metricSeriesAccumulator struct {
	spec         BatchSeriesSpec
	compression  float64
	needDigest   bool
	needSummary  bool
	needRate     bool
	groups       map[rollupKey]*rollupAggregateState
	rateGroups   map[rollupKey]*rollupAggregateState
	windowStart  int64
	alignedStart bool
}

// SeriesBatch is the single rollup query implementation. It resolves metric
// metadata once, scans each selected backing tier once, and streams rows into
// the final output buckets.
func (s *Store) SeriesBatch(ctx context.Context, query BatchSeriesQuery, now time.Time) (BatchSeriesResult, error) {
	if err := s.ensureOpen(); err != nil {
		return BatchSeriesResult{}, err
	}
	if err := query.Validate(); err != nil {
		return BatchSeriesResult{}, err
	}
	return s.seriesBatchAt(ctx, query.normalized(), now.UTC(), nil)
}

// GetMetrics loads the requested metric definitions with one database query.
func (s *Store) GetMetrics(ctx context.Context, metricNames []string) (map[string]Definition, error) {
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	if len(metricNames) == 0 {
		return map[string]Definition{}, nil
	}
	return s.loadBatchDefinitions(ctx, metricNames)
}

func (s *Store) seriesBatchAt(ctx context.Context, query BatchSeriesQuery, now time.Time, forcedResolutions map[string]time.Duration) (BatchSeriesResult, error) {
	// Destructive transitions change SQLite and the in-memory buckets in
	// separate steps. Keep one process-local view across the dictionaries,
	// persisted scans and memory scans, including with a separate read pool.
	s.retentionMu.RLock()
	defer s.retentionMu.RUnlock()
	if err := s.ensureOpen(); err != nil {
		return BatchSeriesResult{}, err
	}
	s.rollupViewMu.RLock()
	defer s.rollupViewMu.RUnlock()
	if err := ctx.Err(); err != nil {
		return BatchSeriesResult{}, err
	}
	if s.hotCommitErr != nil {
		return BatchSeriesResult{}, s.hotCommitErr
	}
	metricNames := make([]string, 0, len(query.Specs))
	for _, spec := range query.Specs {
		metricNames = append(metricNames, spec.MetricName)
	}
	definitions, err := s.loadBatchDefinitions(ctx, metricNames)
	if err != nil {
		return BatchSeriesResult{}, err
	}

	result := BatchSeriesResult{
		Definitions: definitions,
		Values:      make(map[string]map[Aggregation][]AggregatePoint, len(query.Specs)),
		Resolutions: make(map[string]time.Duration, len(query.Specs)),
	}
	accumulators := make(map[string]*metricSeriesAccumulator, len(query.Specs))
	groups := make(map[batchSeriesGroupKey]*batchSeriesGroup)
	for _, spec := range query.Specs {
		values := make(map[Aggregation][]AggregatePoint, len(spec.Aggregations))
		windowStart := query.Start.UnixMilli()
		if spec.AlignedStart {
			windowStart = ceilMillis(query.Start)
		}
		accumulator := &metricSeriesAccumulator{
			spec: spec, compression: s.cfg.RollupPolicy.compression(),
			windowStart:  windowStart,
			alignedStart: spec.AlignedStart,
			groups:       make(map[rollupKey]*rollupAggregateState), rateGroups: make(map[rollupKey]*rollupAggregateState),
		}
		for _, aggregation := range spec.Aggregations {
			values[aggregation] = []AggregatePoint{}
			if aggregation == AggRate {
				accumulator.needRate = true
			} else {
				accumulator.needSummary = true
			}
			if isPercentile(aggregation) {
				accumulator.needDigest = true
			}
		}
		result.Values[spec.MetricName] = values
		accumulators[spec.MetricName] = accumulator

		policy := s.cfg.RollupPolicy
		if definition, ok := definitions[spec.MetricName]; ok {
			if definition.RetentionDays <= 0 {
				continue
			}
			policy = policy.withMetricRetention(time.Duration(definition.RetentionDays) * 24 * time.Hour)
		}
		if len(policy.Tiers) == 0 {
			continue
		}
		backingInterval := spec.Interval
		if spec.WholeWindow {
			backingInterval = time.Minute
		}
		resolution := seriesResolutionForPolicy(query.Start, backingInterval, now, policy)
		if spec.WholeWindow || spec.FinestResolution {
			resolution = policy.Tiers[len(policy.Tiers)-1].Interval
			for _, tier := range policy.Tiers {
				if !now.Add(-tier.Retention).After(query.Start) {
					resolution = tier.Interval
					break
				}
			}
		}
		if forced, ok := forcedResolutions[spec.MetricName]; ok {
			resolution = forced
		}
		result.Resolutions[spec.MetricName] = resolution
		key := batchSeriesGroupKey{resolution: resolution, needDigest: accumulator.needDigest, alignedStart: spec.AlignedStart}
		group := groups[key]
		if group == nil {
			group = &batchSeriesGroup{key: key, metricNames: make(map[string]struct{})}
			groups[key] = group
		}
		group.metricNames[spec.MetricName] = struct{}{}
		group.fields |= rollupFieldsForAggregations(spec.Aggregations)
	}

	seriesByID, seriesByIdentity, err := s.loadSeriesDictionary(ctx, seriesDictionaryPlan{
		MetricNames: metricNames,
		EntityIDs:   query.EntityIDs,
		Tags:        query.Tags,
	})
	if err != nil {
		return BatchSeriesResult{}, err
	}

	orderedGroups := make([]*batchSeriesGroup, 0, len(groups))
	for _, group := range groups {
		orderedGroups = append(orderedGroups, group)
	}
	sort.Slice(orderedGroups, func(i, j int) bool {
		if orderedGroups[i].key.resolution != orderedGroups[j].key.resolution {
			return orderedGroups[i].key.resolution < orderedGroups[j].key.resolution
		}
		if orderedGroups[i].key.alignedStart != orderedGroups[j].key.alignedStart {
			return !orderedGroups[i].key.alignedStart
		}
		return !orderedGroups[i].key.needDigest && orderedGroups[j].key.needDigest
	})
	for _, group := range orderedGroups {
		if err := s.scanPersistedRollupGroup(ctx, query, group, seriesByID, accumulators); err != nil {
			return BatchSeriesResult{}, err
		}
		if err := s.scanMemoryRollupGroup(ctx, query, group, seriesByIdentity, accumulators); err != nil {
			return BatchSeriesResult{}, err
		}
	}

	for metricName, accumulator := range accumulators {
		values, err := accumulator.points(query.Order)
		if err != nil {
			return BatchSeriesResult{}, err
		}
		result.Values[metricName] = values
	}
	return result, nil
}

func (s *Store) loadBatchDefinitions(ctx context.Context, metricNames []string) (map[string]Definition, error) {
	args := make([]any, 0, len(metricNames))
	placeholders := make([]string, 0, len(metricNames))
	for _, metricName := range metricNames {
		args = append(args, metricName)
		placeholders = append(placeholders, s.dialect.placeholder(len(args)))
	}
	rows, err := s.reader().QueryContext(ctx, fmt.Sprintf(
		"SELECT name, type, unit, description, retention_days, metadata, created_at_milli, updated_at_milli FROM %s WHERE name IN (%s) ORDER BY name ASC",
		s.tables.definitions, strings.Join(placeholders, ", "),
	), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	definitions := make(map[string]Definition, len(metricNames))
	for rows.Next() {
		definition, err := scanDefinition(rows)
		if err != nil {
			return nil, err
		}
		definitions[definition.Name] = definition
	}
	return definitions, rows.Err()
}

func (s *Store) loadSeriesDictionary(ctx context.Context, plan seriesDictionaryPlan) (map[int64]*seriesReadMeta, map[seriesIdentity]*seriesReadMeta, error) {
	rendered := s.dialect.renderSeriesDictionary(s.tables, s.cfg.TablePrefix+"series_metric_entity_idx", plan)
	rows, err := s.reader().QueryContext(ctx, rendered.Query, rendered.Args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	byID := make(map[int64]*seriesReadMeta)
	byIdentity := make(map[seriesIdentity]*seriesReadMeta)
	for rows.Next() {
		var meta seriesReadMeta
		var rawTags any
		if err := readBudgetAfterScan(ctx, rows.Scan(&meta.id, &meta.metricName, &meta.entityID, &meta.tagsHash, &rawTags)); err != nil {
			return nil, nil, err
		}
		meta.tagsJSON, err = rawJSONToString(rawTags)
		if err != nil {
			return nil, nil, err
		}
		meta.tags, err = rollupTagsFromJSON(meta.tagsJSON)
		if err != nil {
			return nil, nil, err
		}
		byID[meta.id] = &meta
		byIdentity[seriesIdentity{metricName: meta.metricName, entityID: meta.entityID, tagsHash: meta.tagsHash}] = &meta
	}
	return byID, byIdentity, rows.Err()
}

func (s *Store) scanPersistedRollupGroup(ctx context.Context, query BatchSeriesQuery, group *batchSeriesGroup, seriesByID map[int64]*seriesReadMeta, accumulators map[string]*metricSeriesAccumulator) error {
	seriesIDs := make([]int64, 0)
	for seriesID, meta := range seriesByID {
		if _, ok := group.metricNames[meta.metricName]; ok {
			seriesIDs = append(seriesIDs, seriesID)
		}
	}
	if len(seriesIDs) == 0 {
		return nil
	}
	sort.Slice(seriesIDs, func(i, j int) bool { return seriesIDs[i] < seriesIDs[j] })
	rendered, found, err := s.renderPersistedRollupRead(ctx, query, group, seriesIDs)
	if err != nil || !found {
		return err
	}
	rows, err := s.reader().QueryContext(ctx, rendered.Query, rendered.Args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var seriesID, bucket, count, firstTS, lastTS int64
	var labelsHash string
	var sum, sumSq, min, max, firstVal, lastVal float64
	var digestBlob []byte
	destinations := []any{&seriesID, &bucket, &count}
	labels := group.key.resolution == time.Minute && len(s.hotReplace) > 0
	if labels {
		destinations = append(destinations, &labelsHash)
	}
	if group.fields&rollupReadSum != 0 {
		destinations = append(destinations, &sum)
	}
	if group.fields&rollupReadSumSq != 0 {
		destinations = append(destinations, &sumSq)
	}
	if group.fields&rollupReadMin != 0 {
		destinations = append(destinations, &min)
	}
	if group.fields&rollupReadMax != 0 {
		destinations = append(destinations, &max)
	}
	if group.fields&rollupReadFirst != 0 {
		destinations = append(destinations, &firstVal, &firstTS)
	}
	if group.fields&rollupReadLast != 0 {
		destinations = append(destinations, &lastVal, &lastTS)
	}
	if group.fields&rollupReadDigest != 0 {
		destinations = append(destinations, &digestBlob)
	}
	for rows.Next() {
		// Scan first: a failing scan is a data problem, and the budget error would
		// answer for it with "narrow the query".
		if err := readBudgetAfterScan(ctx, rows.Scan(destinations...)); err != nil {
			return err
		}
		meta := seriesByID[seriesID]
		if labels {
			key := hotRollupKey{metricName: meta.metricName, entityID: meta.entityID, tagsHash: meta.tagsHash, labelsHash: labelsHash, bucket: bucket}
			if _, replaced := s.hotReplace[key]; replaced {
				continue
			}
		}
		accumulator := accumulators[meta.metricName]
		state := accumulator.consume(meta, bucket, count, sum, sumSq, min, max, firstVal, firstTS, lastVal, lastTS, nil)
		if accumulator.needDigest {
			if err := mergeEncodedRollupDigest(state.summary.digest, count, min, max, digestBlob); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

// renderPersistedRollupRead renders the single query that reads one persisted
// rollup group for an exact series set. found is false when the group's tier has
// no resolution row, which means there is nothing persisted to read.
//
// The series set is known here, which is what lets the access path be chosen
// from its size: a read that names a handful of series is driven by the series
// index instead of being pinned to (resolution_id, bucket_milli). See
// Store.rollupReadIndex.
func (s *Store) renderPersistedRollupRead(ctx context.Context, query BatchSeriesQuery, group *batchSeriesGroup, seriesIDs []int64) (renderedSQL, bool, error) {
	resolutionID, found, err := s.resolveResolutionID(ctx, group.key.resolution)
	if err != nil || !found {
		return renderedSQL{}, false, err
	}
	start := rollupStartMillis(query.Start, group.key.resolution.Milliseconds(), group.key.alignedStart)
	return s.dialect.renderRollupRead(s.tables, s.rollupReadIndex(ctx, len(seriesIDs)), rollupReadPlan{
		SeriesIDs:    seriesIDs,
		ResolutionID: resolutionID,
		StartMilli:   start,
		EndMilli:     query.End.UnixMilli(),
		Fields:       group.fields,
		Labels:       group.key.resolution == time.Minute && len(s.hotReplace) > 0,
	}), true, nil
}

func ceilMillis(t time.Time) int64 {
	ms := t.UnixMilli()
	if !t.Equal(time.UnixMilli(ms)) && ms < math.MaxInt64 {
		return ms + 1
	}
	return ms
}

// Default queries include the backing bucket containing the start. AlignedStart
// skips a crossing bucket, including when the start is only 1 ns past its edge.
func rollupStartMillis(at time.Time, resolution int64, alignedStart bool) int64 {
	start := at.UnixMilli()
	if alignedStart {
		start = ceilMillis(at)
	}
	if resolution <= 0 {
		return start
	}
	bucket := bucketStartMillis(start, resolution)
	if alignedStart && bucket < start {
		if bucket > math.MaxInt64-resolution {
			return math.MaxInt64
		}
		return bucket + resolution
	}
	return bucket
}

// readBudgetAfterScan charges one scanned row and reports a scan failure first.
//
// A failed scan is a data problem; a budget error is a capacity statement telling
// the caller to narrow the query. Letting the budget win hides a corrupt or
// truncated row behind advice that cannot fix it. Passing the scan error in as an
// argument makes the order structural rather than a convention each loop has to
// remember.
func readBudgetAfterScan(ctx context.Context, scanErr error) error {
	if scanErr != nil {
		return scanErr
	}
	return spendReadBudget(ctx, 1)
}

func rollupFieldsForAggregations(aggregations []Aggregation) rollupReadFields {
	var fields rollupReadFields
	for _, aggregation := range aggregations {
		switch aggregation {
		case AggAvg, AggSum:
			fields |= rollupReadSum
		case AggMin:
			fields |= rollupReadMin
		case AggMax:
			fields |= rollupReadMax
		case AggFirst:
			fields |= rollupReadFirst
		case AggLast, AggRate:
			fields |= rollupReadLast
		case AggDelta:
			// Delta needs both ends of the bucket to know how much it grew.
			fields |= rollupReadFirst | rollupReadLast
		case AggStdDev:
			fields |= rollupReadSum | rollupReadSumSq
		default:
			if isPercentile(aggregation) {
				fields |= rollupReadMin | rollupReadMax | rollupReadDigest
			}
		}
	}
	return fields
}

func (s *Store) resolveResolutionID(ctx context.Context, resolution time.Duration) (int64, bool, error) {
	var resolutionID int64
	err := s.reader().QueryRowContext(ctx,
		"SELECT id FROM "+s.tables.resolutions+" WHERE resolution_milli = "+s.dialect.placeholder(1),
		resolution.Milliseconds(),
	).Scan(&resolutionID)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	return resolutionID, err == nil, err
}

func (s *Store) scanMemoryRollupGroup(ctx context.Context, query BatchSeriesQuery, group *batchSeriesGroup, seriesByIdentity map[seriesIdentity]*seriesReadMeta, accumulators map[string]*metricSeriesAccumulator) error {
	if group.key.resolution == time.Minute {
		return s.scanHotRollupGroup(ctx, query, group, seriesByIdentity, accumulators)
	}
	return s.scanCoarseRollupGroup(ctx, query, group, seriesByIdentity, accumulators)
}

func (s *Store) scanHotRollupGroup(ctx context.Context, query BatchSeriesQuery, group *batchSeriesGroup, seriesByIdentity map[seriesIdentity]*seriesReadMeta, accumulators map[string]*metricSeriesAccumulator) error {
	start := rollupStartMillis(query.Start, time.Minute.Milliseconds(), group.key.alignedStart)
	end := query.End.UnixMilli()
	entityIDs := stringSet(query.EntityIDs)
	s.hotMu.RLock()
	defer s.hotMu.RUnlock()
	for key, bucket := range s.hot {
		if err := spendReadBudget(ctx, 0); err != nil {
			return err
		}
		if _, ok := group.metricNames[key.metricName]; !ok || key.bucket < start || key.bucket > end || bucket.count == 0 {
			continue
		}
		if len(entityIDs) > 0 {
			if _, ok := entityIDs[key.entityID]; !ok {
				continue
			}
		}
		meta, matched, err := memorySeriesMeta(seriesByIdentity, key.metricName, key.entityID, key.tagsHash, bucket.tagsJSON, query.Tags)
		if err != nil {
			return err
		}
		if !matched {
			continue
		}
		if err := spendReadBudget(ctx, 1); err != nil {
			return err
		}
		accumulators[key.metricName].consume(meta, key.bucket, bucket.count, bucket.sum, bucket.sumSq, bucket.min, bucket.max, bucket.firstVal, bucket.firstTS, bucket.lastVal, bucket.lastTS, bucket.digest)
	}
	return nil
}

func (s *Store) scanCoarseRollupGroup(ctx context.Context, query BatchSeriesQuery, group *batchSeriesGroup, seriesByIdentity map[seriesIdentity]*seriesReadMeta, accumulators map[string]*metricSeriesAccumulator) error {
	start := rollupStartMillis(query.Start, group.key.resolution.Milliseconds(), group.key.alignedStart)
	end := query.End.UnixMilli()
	entityIDs := stringSet(query.EntityIDs)
	s.coarseMu.RLock()
	defer s.coarseMu.RUnlock()
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	checked := make(map[coarseRollupKey]struct{})
	rates := make(map[string]map[rollupRateSourceKey]rollupRateSource)
	// A staged finer parent has not yet propagated to the requested tier.
	// Fold disjoint pending levels together, but refuse durable ancestors that
	// could otherwise be counted twice. Probe costs use the request budget.
	for key, parent := range s.coarse {
		if err := spendReadBudget(ctx, 0); err != nil {
			return err
		}
		if key.interval > group.key.resolution || (key.interval < group.key.resolution && !containsRollupInterval(parent.higher, group.key.resolution)) {
			continue
		}
		ancestorBucket := bucketStartMillis(key.bucket, group.key.resolution.Milliseconds())
		if ancestorBucket < start || ancestorBucket > end {
			continue
		}
		if _, ok := group.metricNames[key.metricName]; !ok {
			continue
		}
		if len(entityIDs) > 0 {
			if _, ok := entityIDs[key.entityID]; !ok {
				continue
			}
		}
		if len(parent.children) == 0 {
			continue
		}
		if err := spendReadBudget(ctx, len(parent.children)); err != nil {
			return err
		}
		childKeys := make([]rollupKey, 0, len(parent.children))
		for childKey := range parent.children {
			childKeys = append(childKeys, childKey)
		}
		sortRollupKeys(childKeys)
		firstChild := parent.children[childKeys[0]]
		meta, matched, err := memorySeriesMeta(seriesByIdentity, key.metricName, key.entityID, key.tagsHash, firstChild.tagsJSON, query.Tags)
		if err != nil {
			return err
		}
		if !matched {
			continue
		}
		if tx == nil {
			tx, err = s.reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
			if err != nil {
				return err
			}
		}
		if err := s.rejectPersistedCoarseAncestorsTx(ctx, tx, key, parent.higher, group.key.resolution, checked, true); err != nil {
			return err
		}
		summary := newRollupBucketWithDigest(s.cfg.RollupPolicy.compression(), group.key.needDigest)
		for _, childKey := range childKeys {
			child := parent.children[childKey]
			mergeRollupValues(summary, child.count, child.sum, child.sumSq, child.min, child.max, child.firstVal, child.firstTS, child.lastVal, child.lastTS, child.digest, group.key.needDigest)
		}
		accumulator := accumulators[key.metricName]
		accumulator.consumeMemorySummary(meta, ancestorBucket, summary)
		if accumulator.needRate {
			bySource := rates[key.metricName]
			if bySource == nil {
				bySource = make(map[rollupRateSourceKey]rollupRateSource)
				rates[key.metricName] = bySource
			}
			sourceKey := rollupRateSourceKey{entityID: key.entityID, tagsHash: key.tagsHash, labelsHash: key.labelsHash, bucket: ancestorBucket}
			old, exists := bySource[sourceKey]
			if !exists || summary.lastTS > old.lastTS {
				bySource[sourceKey] = rollupRateSource{meta: meta, lastTS: summary.lastTS, value: summary.lastVal}
			}
		}
	}
	for metricName, bySource := range rates {
		keys := make([]rollupRateSourceKey, 0, len(bySource))
		for key := range bySource {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].bucket != keys[j].bucket {
				return keys[i].bucket < keys[j].bucket
			}
			if keys[i].entityID != keys[j].entityID {
				return keys[i].entityID < keys[j].entityID
			}
			if keys[i].tagsHash != keys[j].tagsHash {
				return keys[i].tagsHash < keys[j].tagsHash
			}
			return keys[i].labelsHash < keys[j].labelsHash
		})
		for _, key := range keys {
			if err := spendReadBudget(ctx, 0); err != nil {
				return err
			}
			value := bySource[key]
			accumulators[metricName].consumeRate(value.meta, key.bucket, value.value, value.lastTS)
		}
	}
	return nil
}

func containsRollupInterval(intervals []time.Duration, interval time.Duration) bool {
	for _, candidate := range intervals {
		if candidate == interval {
			return true
		}
	}
	return false
}

func memorySeriesMeta(seriesByIdentity map[seriesIdentity]*seriesReadMeta, metricName, entityID, tagsHash, tagsJSON string, filter map[string]string) (*seriesReadMeta, bool, error) {
	identity := seriesIdentity{metricName: metricName, entityID: entityID, tagsHash: tagsHash}
	if meta := seriesByIdentity[identity]; meta != nil {
		return meta, true, nil
	}
	tags, err := rollupTagsFromJSON(tagsJSON)
	if err != nil {
		return nil, false, err
	}
	for key, value := range filter {
		if tags[key] != value {
			return nil, false, nil
		}
	}
	meta := &seriesReadMeta{metricName: metricName, entityID: entityID, tagsHash: tagsHash, tagsJSON: tagsJSON, tags: tags}
	seriesByIdentity[identity] = meta
	return meta, true, nil
}

func stringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func (a *metricSeriesAccumulator) consume(meta *seriesReadMeta, sourceBucket, count int64, sum, sumSq, min, max, firstVal float64, firstTS int64, lastVal float64, lastTS int64, digest *TDigest) *rollupAggregateState {
	key := a.outputKey(meta, sourceBucket)
	var state *rollupAggregateState
	if a.needSummary {
		state = a.summaryState(meta, key)
		mergeRollupValues(state.summary, count, sum, sumSq, min, max, firstVal, firstTS, lastVal, lastTS, digest, a.needDigest)
	}
	if a.needRate {
		a.consumeRate(meta, sourceBucket, lastVal, lastTS)
	}
	return state
}

func (a *metricSeriesAccumulator) outputKey(meta *seriesReadMeta, sourceBucket int64) rollupKey {
	key := rollupKey{bucket: bucketStartMillis(sourceBucket, a.spec.Interval.Milliseconds())}
	if a.alignedStart && key.bucket < a.windowStart {
		key.bucket = a.windowStart
	}
	if a.spec.WholeWindow {
		key.bucket = a.windowStart
	}
	if a.spec.PreserveSeries {
		key.entityID = meta.entityID
		key.tagsHash = meta.tagsHash
	}
	return key
}

func (a *metricSeriesAccumulator) summaryState(meta *seriesReadMeta, key rollupKey) *rollupAggregateState {
	state := a.groups[key]
	if state == nil {
		state = &rollupAggregateState{summary: newRollupBucketWithDigest(a.compression, a.needDigest)}
		if a.spec.PreserveSeries {
			state.tags = meta.tags
		}
		a.groups[key] = state
	}
	return state
}

func (a *metricSeriesAccumulator) consumeMemorySummary(meta *seriesReadMeta, sourceBucket int64, summary *rollupBucket) {
	if !a.needSummary {
		return
	}
	state := a.summaryState(meta, a.outputKey(meta, sourceBucket))
	mergeRollupValues(state.summary, summary.count, summary.sum, summary.sumSq, summary.min, summary.max,
		summary.firstVal, summary.firstTS, summary.lastVal, summary.lastTS, summary.digest, a.needDigest)
}

func (a *metricSeriesAccumulator) consumeRate(meta *seriesReadMeta, sourceBucket int64, value float64, timestamp int64) {
	key := a.outputKey(meta, sourceBucket)
	rateKey := rollupKey{bucket: key.bucket, entityID: meta.entityID, tagsHash: meta.tagsHash}
	state := a.rateGroups[rateKey]
	if state == nil {
		state = &rollupAggregateState{tags: meta.tags}
		a.rateGroups[rateKey] = state
	}
	state.rateSamples = append(state.rateSamples, rollupRateSample{timestamp: timestamp, value: value})
}

func mergeEncodedRollupDigest(target *TDigest, count int64, min, max float64, blob []byte) error {
	if count == 0 {
		return nil
	}
	if len(blob) == 0 {
		if min != max {
			return fmt.Errorf("metric: missing t-digest for rollup with %d samples", count)
		}
		target.Add(min, float64(count))
		return nil
	}
	digest, err := DecodeTDigest(blob)
	if err != nil {
		return err
	}
	target.Merge(digest)
	return nil
}

func mergeRollupValues(target *rollupBucket, count int64, sum, sumSq, min, max, firstVal float64, firstTS int64, lastVal float64, lastTS int64, digest *TDigest, includeDigest bool) {
	if count == 0 {
		return
	}
	if target.count == 0 {
		target.min, target.max = min, max
		target.firstVal, target.firstTS = firstVal, firstTS
		target.lastVal, target.lastTS = lastVal, lastTS
	} else {
		if min < target.min {
			target.min = min
		}
		if max > target.max {
			target.max = max
		}
		if firstTS < target.firstTS {
			target.firstVal, target.firstTS = firstVal, firstTS
		}
		if lastTS > target.lastTS {
			target.lastVal, target.lastTS = lastVal, lastTS
		}
	}
	target.count += count
	target.sum += sum
	target.sumSq += sumSq
	if includeDigest && digest != nil {
		target.digest.Merge(digest)
	}
}

func (a *metricSeriesAccumulator) points(order Order) (map[Aggregation][]AggregatePoint, error) {
	values := make(map[Aggregation][]AggregatePoint, len(a.spec.Aggregations))
	var summaryKeys []rollupKey
	if a.needSummary {
		summaryKeys = make([]rollupKey, 0, len(a.groups))
		for key := range a.groups {
			summaryKeys = append(summaryKeys, key)
		}
		sortRollupKeys(summaryKeys)
	}
	var rateKeys []rollupKey
	if a.needRate {
		rateKeys = make([]rollupKey, 0, len(a.rateGroups))
		for key, state := range a.rateGroups {
			rateKeys = append(rateKeys, key)
			sort.SliceStable(state.rateSamples, func(i, j int) bool { return state.rateSamples[i].timestamp < state.rateSamples[j].timestamp })
		}
		sortRollupKeys(rateKeys)
	}
	for _, aggregation := range a.spec.Aggregations {
		keys := summaryKeys
		if aggregation == AggRate {
			keys = rateKeys
		}
		start, end, step := 0, len(keys), 1
		if order == OrderDesc {
			start, end, step = len(keys)-1, -1, -1
		}
		points := make([]AggregatePoint, 0, len(keys))
		for keyIndex := start; keyIndex != end; keyIndex += step {
			key := keys[keyIndex]
			state := a.groups[key]
			count, value := 0, 0.0
			if aggregation == AggRate {
				state = a.rateGroups[key]
				value = rollupCounterRate(state.rateSamples)
				count = len(state.rateSamples)
			} else {
				var ok bool
				value, ok = state.summary.value(aggregation)
				if !ok {
					return nil, fmt.Errorf("%w: aggregation %q requires raw samples", ErrInvalidArgument, aggregation)
				}
				count = int(state.summary.count)
			}
			points = append(points, AggregatePoint{
				MetricName: a.spec.MetricName,
				EntityID:   key.entityID,
				Bucket:     fromMillis(key.bucket),
				Value:      value,
				Count:      count,
				Tags:       state.tags,
			})
		}
		values[aggregation] = points
	}
	return values, nil
}

func rollupCounterRate(samples []rollupRateSample) float64 {
	if len(samples) < 2 {
		return 0
	}
	seconds := float64(samples[len(samples)-1].timestamp-samples[0].timestamp) / 1000
	if seconds <= 0 {
		return 0
	}
	increase := 0.0
	for i := 1; i < len(samples); i++ {
		if delta := samples[i].value - samples[i-1].value; delta > 0 {
			increase += delta
		}
	}
	return increase / seconds
}
