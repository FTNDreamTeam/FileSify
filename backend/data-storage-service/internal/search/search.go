package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v8"
)

const filesIndex = "files"

const filesMapping = `{
  "settings": {
    "analysis": {
      "analyzer": {
        "filename_analyzer": {
          "type": "custom",
          "tokenizer": "standard",
          "filter": ["lowercase", "word_delimiter_graph"]
        }
      }
    }
  },
  "mappings": {
    "properties": {
      "name":          { "type": "text", "analyzer": "filename_analyzer", "fields": { "keyword": { "type": "keyword", "ignore_above": 256 } } },
      "path":          { "type": "keyword" },
      "owner_id":      { "type": "keyword" },
      "owner_name":    { "type": "text" },
      "accessible_by": { "type": "keyword" },
      "is_directory":  { "type": "boolean" },
      "size_bytes":    { "type": "long" },
      "mime_type":     { "type": "keyword" },
      "created_at":    { "type": "date" }
    }
  }
}`

type Client struct {
	es *elasticsearch.Client
}

func NewClient(addr string) (*Client, error) {
	es, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses: []string{addr},
	})
	if err != nil {
		return nil, fmt.Errorf("create es client: %w", err)
	}
	return &Client{es: es}, nil
}

// EnsureIndex creates the "files" index if it doesn't already exist
func (c *Client) EnsureIndex(ctx context.Context) error {
	res, err := c.es.Indices.Exists(
		[]string{filesIndex},
		c.es.Indices.Exists.WithContext(ctx),
	)
	if err != nil {
		return fmt.Errorf("check index existence: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == 200 {
		return nil // Index already exists, nothing to do
	}

	res, err = c.es.Indices.Create(
		filesIndex,
		c.es.Indices.Create.WithBody(strings.NewReader(filesMapping)),
		c.es.Indices.Create.WithContext(ctx),
	)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		body, _ := io.ReadAll(res.Body)
		return fmt.Errorf("create index failed [%s]: %s", res.Status(), string(body))
	}
	return nil
}

// FileDocument represents the exact shape of the data stored in Elasticsearch
type FileDocument struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	OwnerID      string    `json:"owner_id"`
	OwnerName    string    `json:"owner_name"`
	AccessibleBy []string  `json:"accessible_by"`
	IsDirectory  bool      `json:"is_directory"`
	SizeBytes    int64     `json:"size_bytes"`
	MimeType     string    `json:"mime_type"`
	CreatedAt    time.Time `json:"created_at"`
}

// IndexDocument inserts or fully replaces a document in Elasticsearch
func (c *Client) IndexDocument(ctx context.Context, doc FileDocument) error {
	body, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("marshal doc: %w", err)
	}
	res, err := c.es.Index(
		filesIndex,
		bytes.NewReader(body),
		c.es.Index.WithDocumentID(doc.ID),
		c.es.Index.WithContext(ctx),
		c.es.Index.WithRefresh("wait_for"),
	)
	if err != nil {
		return fmt.Errorf("index document: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(res.Body)
		return fmt.Errorf("index failed [%s]: %s", res.Status(), string(b))
	}
	return nil
}

// DeleteDocument removes a single file or folder from the index by its ID
func (c *Client) DeleteDocument(ctx context.Context, id string) error {
	res, err := c.es.Delete(
		filesIndex,
		id,
		c.es.Delete.WithContext(ctx),
		c.es.Delete.WithRefresh("wait_for"),
	)
	if err != nil {
		return fmt.Errorf("delete document: %w", err)
	}
	defer res.Body.Close()
	// 404 means it's already gone, which is fine for our purposes.
	if res.IsError() && res.StatusCode != 404 {
		b, _ := io.ReadAll(res.Body)
		return fmt.Errorf("delete failed [%s]: %s", res.Status(), string(b))
	}
	return nil
}

// DeleteByPath deletes all documents whose path starts with the given prefix
// Used during the folder deletion saga to clean up the folder and all its children
func (c *Client) DeleteByPath(ctx context.Context, prefix string) error {
	query := map[string]interface{}{
		"query": map[string]interface{}{
			"prefix": map[string]interface{}{"path": prefix},
		},
	}
	body, err := json.Marshal(query)
	if err != nil {
		return fmt.Errorf("marshal query: %w", err)
	}
	res, err := c.es.DeleteByQuery(
		[]string{filesIndex},
		bytes.NewReader(body),
		c.es.DeleteByQuery.WithContext(ctx),
		c.es.DeleteByQuery.WithRefresh(true),
	)
	if err != nil {
		return fmt.Errorf("delete by query: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(res.Body)
		return fmt.Errorf("delete by query failed [%s]: %s", res.Status(), string(b))
	}
	return nil
}

// SearchResult is the data structure returned to the API layer
type SearchResult struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	OwnerID     string    `json:"owner_id"`
	OwnerName   string    `json:"owner_name"`
	IsDirectory bool      `json:"is_directory"`
	SizeBytes   int64     `json:"size_bytes"`
	MimeType    string    `json:"mime_type"`
	CreatedAt   time.Time `json:"created_at"`
}

// Search performs a fuzzy, partial-match search restricted to files the user has access to
func (c *Client) Search(ctx context.Context, principalIDs []string, query string, limit int) ([]SearchResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 20 // Default page size
	}
	q := strings.TrimSpace(query)

	var body map[string]interface{}
	if q == "" {
		// Empty query: List the user's most recently created files/folders.
		body = map[string]interface{}{
			"size": limit,
			"query": map[string]interface{}{
				"terms": map[string]interface{}{"accessible_by": principalIDs},
			},
			"sort": []interface{}{
				map[string]interface{}{"created_at": map[string]interface{}{"order": "desc"}},
			},
		}
	} else {
		// Non-empty query: Perform fuzzy search and enforce access control.
		body = map[string]interface{}{
			"size": limit,
			"query": map[string]interface{}{
				"bool": map[string]interface{}{
					"must": []interface{}{
						map[string]interface{}{
							"bool": map[string]interface{}{
								"should": []interface{}{
									// 1. Prefix match (e.g., "rep" matches "report.pdf")
									map[string]interface{}{
										"prefix": map[string]interface{}{
											"name.keyword": map[string]interface{}{"value": q, "boost": 5},
										},
									},
									// 2. Fuzzy match on analyzed text (handles partial words & typos)
									map[string]interface{}{
										"match": map[string]interface{}{
											"name": map[string]interface{}{"query": q, "fuzziness": "AUTO", "boost": 3},
										},
									},
									// 3. Fuzzy match on the exact keyword (helps with single-token filenames)
									map[string]interface{}{
										"match": map[string]interface{}{
											"name.keyword": map[string]interface{}{"query": q, "fuzziness": "AUTO", "boost": 2},
										},
									},
								},
								"minimum_should_match": 1,
							},
						},
					},
					// Access Control: Only return documents where the user is in `accessible_by`
					"filter": []interface{}{
						map[string]interface{}{
							"terms": map[string]interface{}{"accessible_by": principalIDs},
						},
					},
				},
			},
		}
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal search body: %w", err)
	}
	res, err := c.es.Search(
		c.es.Search.WithContext(ctx),
		c.es.Search.WithIndex(filesIndex),
		c.es.Search.WithBody(bytes.NewReader(payload)),
	)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		b, _ := io.ReadAll(res.Body)
		return nil, fmt.Errorf("search failed [%s]: %s", res.Status(), string(b))
	}

	// Parse the Elasticsearch JSON response
	var esResp struct {
		Hits struct {
			Hits []struct {
				Source SearchResult `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(res.Body).Decode(&esResp); err != nil {
		return nil, fmt.Errorf("decode search response: %w", err)
	}

	// Extract the actual documents from the hits array
	out := make([]SearchResult, 0, len(esResp.Hits.Hits))
	for _, h := range esResp.Hits.Hits {
		out = append(out, h.Source)
	}
	return out, nil
}
