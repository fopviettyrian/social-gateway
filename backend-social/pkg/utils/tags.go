package utils

import (
	"regexp"
	"strings"
)

// ExtractTags extracts @mentions and #hashtags from text
// Returns: cleanedText (without tags), tags (comma-separated)
func ExtractTags(content string) (cleanedText string, tags string) {
	// Regex to match @username and #hashtag
	mentionRegex := regexp.MustCompile(`@[a-zA-Z0-9_]+`)
	hashtagRegex := regexp.MustCompile(`#[a-zA-Z0-9_]+`)

	// Find all matches
	mentions := mentionRegex.FindAllString(content, -1)
	hashtags := hashtagRegex.FindAllString(content, -1)

	// Combine and deduplicate
	tagMap := make(map[string]bool)
	for _, mention := range mentions {
		tagMap[mention] = true
	}
	for _, hashtag := range hashtags {
		tagMap[hashtag] = true
	}

	// Convert to slice
	var tagList []string
	for tag := range tagMap {
		tagList = append(tagList, tag)
	}

	// Join tags
	tags = strings.Join(tagList, ",")

	// Remove tags from content (replace with space to avoid word joining)
	cleanedText = mentionRegex.ReplaceAllString(content, "")
	cleanedText = hashtagRegex.ReplaceAllString(cleanedText, "")
	
	// Clean up extra whitespace
	cleanedText = strings.TrimSpace(cleanedText)
	cleanedText = regexp.MustCompile(`\s+`).ReplaceAllString(cleanedText, " ")

	return cleanedText, tags
}
