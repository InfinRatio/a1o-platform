package controller

import (
	"fmt"
	"github.com/InfinRatio/a1o-platform/common/config"
	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/common/helper"
	"github.com/InfinRatio/a1o-platform/common/network"
	"github.com/InfinRatio/a1o-platform/common/random"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
)

func GetAllTokens(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userId := c.GetInt(ctxkey.Id)
	p, _ := strconv.Atoi(c.Query("p"))
	if p < 0 {
		p = 0
	}

	order := c.Query("order")
	tokens, err := model.GetAllUserTokens(userId, p*config.ItemsPerPage, config.ItemsPerPage, order)

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    publicTokens(tokens),
	})
	return
}

func SearchTokens(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userId := c.GetInt(ctxkey.Id)
	keyword := c.Query("keyword")
	tokens, err := model.SearchUserTokens(userId, keyword)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    publicTokens(tokens),
	})
	return
}

func GetToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := strconv.Atoi(c.Param("id"))
	userId := c.GetInt(ctxkey.Id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	token, err := getPublicToken(id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    token.PublicToken(),
	})
	return
}

func validateToken(c *gin.Context, token model.Token) error {
	if strings.TrimSpace(token.Name) == model.ChatTokenName {
		return fmt.Errorf("保留的令牌名称")
	}
	if token.RemainQuota < 0 && !token.UnlimitedQuota {
		return fmt.Errorf("令牌额度不能为负数")
	}
	if token.RateLimitRPM < 0 || token.RateLimitRPM > 100000 {
		return fmt.Errorf("每分钟请求数须在 0-100000 之间")
	}
	if len(token.Name) > 30 {
		return fmt.Errorf("令牌名称过长")
	}
	if token.Subnet != nil && *token.Subnet != "" {
		err := network.IsValidSubnets(*token.Subnet)
		if err != nil {
			return fmt.Errorf("无效的网段：%s", err.Error())
		}
	}
	return nil
}

func AddToken(c *gin.Context) {
	token := model.Token{}
	err := c.ShouldBindJSON(&token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": friendlyBindError(err),
		})
		return
	}
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}

	secret := random.GenerateKey()
	cleanToken := model.Token{
		UserId:         c.GetInt(ctxkey.Id),
		Name:           token.Name,
		Key:            model.HashTokenKey(secret),
		KeyPrefix:      model.TokenKeyPrefix(secret),
		RateLimitRPM:   token.RateLimitRPM,
		CreatedTime:    helper.GetTimestamp(),
		AccessedTime:   helper.GetTimestamp(),
		ExpiredTime:    token.ExpiredTime,
		RemainQuota:    token.RemainQuota,
		UnlimitedQuota: token.UnlimitedQuota,
		Models:         token.Models,
		Subnet:         token.Subnet,
	}
	err = cleanToken.Insert()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.Header("Cache-Control", "no-store")
	public := cleanToken.PublicToken()
	public.Key = secret
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": public})
	return
}

func DeleteToken(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt(ctxkey.Id)
	err := model.DeleteTokenById(id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func UpdateToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	userId := c.GetInt(ctxkey.Id)
	statusOnly := c.Query("status_only")
	var input struct {
		model.Token
		RemainQuota *int64 `json:"remain_quota"`
	}
	err := c.ShouldBindJSON(&input)
	token := input.Token
	if input.RemainQuota != nil {
		token.RemainQuota = *input.RemainQuota
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": friendlyBindError(err),
		})
		return
	}
	err = validateToken(c, token)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": fmt.Sprintf("参数错误：%s", err.Error()),
		})
		return
	}
	cleanToken, err := getPublicToken(token.Id, userId)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if statusOnly != "" && token.Status == model.TokenStatusEnabled {
		if cleanToken.ExpiredTime <= helper.GetTimestamp() && cleanToken.ExpiredTime != -1 {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "令牌已过期，无法启用，请先修改令牌过期时间，或者设置为永不过期",
			})
			return
		}
		if cleanToken.RemainQuota <= 0 && !cleanToken.UnlimitedQuota {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "令牌可用额度已用尽，无法启用，请先修改令牌剩余额度，或者设置为无限额度",
			})
			return
		}
	}
	if statusOnly != "" {
		if token.Status != model.TokenStatusEnabled && token.Status != model.TokenStatusDisabled {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid status"})
			return
		}
		cleanToken.Status = token.Status
	} else {
		// If you add more fields, please also update token.Update()
		cleanToken.Name = token.Name
		cleanToken.ExpiredTime = token.ExpiredTime
		if input.RemainQuota != nil {
			cleanToken.RemainQuota = token.RemainQuota
		}
		cleanToken.UnlimitedQuota = token.UnlimitedQuota
		cleanToken.Models = token.Models
		cleanToken.Subnet = token.Subnet
		cleanToken.RateLimitRPM = token.RateLimitRPM
	}
	if statusOnly != "" {
		err = cleanToken.SelectUpdate()
	} else {
		err = cleanToken.UpdateSettings(input.RemainQuota != nil)
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    cleanToken.PublicToken(),
	})
	return
}

func publicTokens(tokens []*model.Token) []model.Token {
	public := make([]model.Token, 0, len(tokens))
	for _, token := range tokens {
		public = append(public, token.PublicToken())
	}
	return public
}

func getPublicToken(id, userID int) (*model.Token, error) {
	token, err := model.GetTokenByIds(id, userID)
	if err == nil && token.Name == model.ChatTokenName {
		return nil, fmt.Errorf("无效的令牌")
	}
	return token, err
}

func RotateToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid token id"})
		return
	}
	token, err := getPublicToken(id, c.GetInt(ctxkey.Id))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "invalid token"})
		return
	}
	secret := random.GenerateKey()
	if err := token.RotateKey(secret); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "token rotation failed"})
		return
	}
	public := token.PublicToken()
	public.Key = secret
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": public})
}
